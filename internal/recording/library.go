package recording

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var fileName = regexp.MustCompile(`^(\d{6})-(\d{3})_t(\d{2,})_([0-9a-f]{32})_p(\d{6})\.(events|txt|dingrec|sealed|owned)$`)
var folderName = regexp.MustCompile(`^(ssh|local|serial|srv)-[A-Za-z0-9_-]*[0-9a-f]{16}$`)
var namedSSHFolder = regexp.MustCompile(`^[\p{L}\p{N}\p{M} _@().-]+-((?:ssh|srv)-[0-9a-f]{16})$`)
var dayName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type Entry struct {
	Bucket    string   `json:"bucket"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Format    string   `json:"format"`
	Status    string   `json:"status"`
	Started   int64    `json:"started"`
	Ended     int64    `json:"ended"`
	Number    uint64   `json:"number"`
	Bytes     int64    `json:"bytes"`
	Dates     []string `json:"dates"`
	Directory string   `json:"directory"`
	Protected bool     `json:"protected"`
	Imported  bool     `json:"imported"`
	Parts     int      `json:"parts"`
}

type Library struct {
	Entries     []Entry  `json:"entries"`
	Bytes       int64    `json:"bytes"`
	Free        uint64   `json:"free"`
	ActiveBytes int64    `json:"activeBytes"`
	Active      int      `json:"active"`
	Reclaimable int64    `json:"reclaimable"`
	Offline     []string `json:"offline"`
}

type source struct {
	root, path string
	part       int
	format     string
	identity   fs.FileInfo
}

type libraryEntry struct {
	Entry
	main, files []source
	sealed      map[string]string
	missing     bool
	owned       bool
}

func (f source) open() (*os.File, error) {
	if f.root == "" {
		info, err := os.Lstat(f.path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || (f.identity != nil && !os.SameFile(info, f.identity)) {
			return nil, ErrFormat
		}
		file, err := os.Open(f.path)
		if err != nil {
			return nil, err
		}
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			file.Close()
			return nil, ErrFormat
		}
		return file, nil
	}
	r, err := openManagedRoot(f.root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err = checkParents(r, f.path); err != nil {
		return nil, err
	}
	info, err := r.Lstat(f.path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || (f.identity != nil && !os.SameFile(info, f.identity)) {
		return nil, ErrFormat
	}
	file, err := r.Open(f.path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		file.Close()
		return nil, ErrFormat
	}
	return file, nil
}

func checkParents(root *os.Root, name string) error {
	parent := filepath.Dir(name)
	for parent != "." {
		info, err := root.Lstat(parent)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ErrFormat
		}
		parent = filepath.Dir(parent)
	}
	return nil
}

func (s *Service) library() (map[string]*libraryEntry, Library, error) {
	s.mu.Lock()
	if s.locked || s.closed {
		s.mu.Unlock()
		return nil, Library{}, ErrLocked
	}
	cfg := s.config
	epoch := s.epoch
	key, names := bytes.Clone(s.key), maps.Clone(s.displayNames)
	defer clear(key)
	imported := make(map[string][]source, len(s.imported))
	for id, files := range s.imported {
		imported[id] = files
	}
	s.mu.Unlock()
	list := Library{Entries: []Entry{}, Offline: []string{}}
	index := make(map[string]*libraryEntry)
	for _, top := range cfg.Roots {
		if err := scanRoot(top, index); err != nil {
			list.Offline = append(list.Offline, top)
		}
	}
	legacyNames := map[string]string{}
	if len(key) > 0 && len(cfg.Salt) == 16 {
		keys := map[[16]byte][]byte{[16]byte(cfg.Salt): key}
		for _, record := range index {
			if record.Format != "dingrec" || len(record.main) == 0 || names[record.Bucket] != "" || legacyNames[record.Bucket] != "" {
				continue
			}
			f, _, _, meta, err := decodePart(record.main[0], "", keys)
			if err == nil {
				f.Close()
				if meta.ID == record.ID {
					legacyNames[record.Bucket] = meta.Name
				}
			}
		}
	}

	for id, files := range imported {
		if len(files) == 0 {
			continue
		}
		entry := &libraryEntry{Entry: Entry{ID: id, Format: files[0].format, Status: "imported", Imported: true, Parts: len(files)}, main: files}
		for i, src := range files {
			fi, err := os.Lstat(src.path)
			if err != nil || !os.SameFile(fi, src.identity) {
				entry.Status = "incomplete"
				continue
			}
			entry.Bytes += fi.Size()
			entry.Ended = max(entry.Ended, fi.ModTime().UnixMilli())
			if entry.Started == 0 {
				entry.Started = fi.ModTime().UnixMilli()
			}
			if src.part != i+1 {
				entry.Status = "incomplete"
			}
		}
		if entry.Format != "dingrec" {
			entry.Name = filepath.Base(files[0].path)
		}
		index[id] = entry
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed {
		return nil, Library{}, ErrLocked
	}
	if s.epoch != epoch {
		return nil, Library{}, ErrLocked
	}
	for bucket, name := range legacyNames {
		s.rememberDisplayNameLocked(bucket, name)
	}

	for id, record := range index {
		if len(record.main) == 0 && !record.Imported {
			delete(index, id)
			continue
		}
		record.Protected = s.config.Protected[id]
		if record.Imported {
			if name := s.importedNames[id]; name != "" {
				record.Name = name
			}
			list.Entries = append(list.Entries, record.Entry)
			continue
		}
		if record.Format == "dingrec" {
			record.Name = s.displayNames[record.Bucket]
		}
		slices.SortFunc(record.main, func(a, b source) int { return a.part - b.part })
		slices.Sort(record.Dates)
		record.Dates = slices.Compact(record.Dates)
		record.Parts = len(record.main)
		for i, file := range record.main {
			if file.part != i+1 {
				record.missing = true
			}
			if file.format == "txt" {
				record.Status = "text"
				if i == 0 {
					record.Format = "txt"
				}
				continue
			}
			seal := record.sealed[strings.TrimSuffix(file.path, "."+file.format)]
			if seal == "" || (i == len(record.main)-1 && seal == "rotate") || (i < len(record.main)-1 && seal == "end") {
				record.Status = "incomplete"
			}
		}
		if record.missing {
			record.Status = "incomplete"
		}
		if active := s.active[id]; active != nil {
			record.Status = "active"
			if active.failed.Load() {
				record.Status = "incomplete"
			}
			list.Active++
			list.ActiveBytes += record.Bytes
		} else if s.canCleanLocked(record, false) == "" {
			list.Reclaimable += record.Bytes
		}
		list.Bytes += record.Bytes
		list.Entries = append(list.Entries, record.Entry)
	}
	slices.SortFunc(list.Entries, func(a, b Entry) int {
		if order := b.Started - a.Started; order != 0 {
			if order < 0 {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return index, list, nil
}

func (s *Service) Library() (Library, error) {
	s.op.Lock()
	defer s.op.Unlock()
	_, list, err := s.library()
	s.mu.Lock()
	root := s.rootFor(s.config.Config)
	list.Active = len(s.active)
	s.mu.Unlock()
	list.Free, _ = diskFree(root)
	return list, err
}

// ApplySavedDisplayNames labels legacy files from their existing saved SSH
// routes without decrypting those files or granting any playback permission.
func (s *Service) ApplySavedDisplayNames(list *Library, known []Terminal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.locked {
		return
	}
	names := make(map[string]string, len(known))
	for _, term := range known {
		names[serverBucket(Metadata{Kind: term.Kind, Target: term.Target}, s.config.GroupKey)] = term.Name
	}
	for i := range list.Entries {
		item := &list.Entries[i]
		if item.Format == "dingrec" && item.Name == "" && !item.Imported {
			item.Name = names[item.Bucket]
		}
	}
}

func scanRoot(path string, index map[string]*libraryEntry) error {
	root, err := openManagedRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		parts := strings.Split(name, "/")
		if d.IsDir() {
			if (len(parts) == 1 && (folderName.MatchString(parts[0]) || namedSSHFolder.MatchString(parts[0]))) || (len(parts) == 2 && dayName.MatchString(parts[1])) {
				return nil
			}
			return fs.SkipDir
		}
		if len(parts) != 3 || !d.Type().IsRegular() {
			return nil
		}
		match := fileName.FindStringSubmatch(parts[2])
		if match == nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		id, ext := match[4], match[6]
		part, _ := strconv.Atoi(match[5])
		number, _ := strconv.ParseUint(match[3], 10, 64)
		at, err := time.ParseInLocation("2006-01-02 150405.000", parts[1]+" "+match[1]+"."+match[2], time.Local)
		if part < 1 || err != nil {
			return nil
		}
		rel := filepath.FromSlash(name)
		file := source{root: path, path: rel, identity: info, part: part, format: ext}
		var meta Metadata
		if ext == "events" || ext == "dingrec" {
			meta, err = inspect(file)
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			if meta.ID != "" && (meta.ID != id || meta.Part != part) {
				return nil
			}
		}
		record := index[id]
		if record == nil {
			bucket := parts[0]
			if match := namedSSHFolder.FindStringSubmatch(bucket); match != nil && strings.HasPrefix(match[1], "srv-") {
				bucket = match[1]
			}
			record = &libraryEntry{Entry: Entry{ID: id, Bucket: bucket, Name: parts[0], Status: "complete",
				Started: at.UnixMilli(), Number: number, Directory: path}, sealed: map[string]string{}}
			if ext == "dingrec" || strings.HasPrefix(bucket, "srv-") && len(bucket) == 20 {
				record.Name = ""
				record.Format = "dingrec"
			}
			index[id] = record
		}
		if record.Directory != path {
			// A record belongs to one root. An imported copy cannot add
			// deletion targets to another root's recording.
			return nil
		}
		record.files = append(record.files, file)
		record.Bytes += info.Size()
		record.Started = min(record.Started, at.UnixMilli())
		record.Ended = max(record.Ended, info.ModTime().UnixMilli())
		record.Dates = append(record.Dates, parts[1])
		base := strings.TrimSuffix(rel, "."+ext)
		if ext == "owned" {
			record.owned = record.owned || info.Size() == 0
			return nil
		}
		if ext == "sealed" {
			// Empty seals are retained for recordings made before the seal
			// distinguished a completed recording from a completed segment.
			switch info.Size() {
			case 0:
				record.sealed[base] = "legacy"
			case 3, 6:
				f, err := file.open()
				if err == nil {
					data, readErr := io.ReadAll(io.LimitReader(f, 7))
					f.Close()
					if readErr == nil && (string(data) == "end" || string(data) == "rotate") {
						record.sealed[base] = string(data)
					}
				}
			}
			return nil
		}
		for i, old := range record.main {
			if old.part == part {
				if ext == "txt" || old.format != "txt" {
					return nil
				}
				record.main = append(record.main[:i], record.main[i+1:]...)
				break
			}
		}
		record.main = append(record.main, file)
		if ext == "events" {
			record.Format = "events"
			if meta.Name != "" {
				record.Name, record.Kind = meta.Name, meta.Kind
				record.Started = meta.Started
			}
		} else if ext == "dingrec" {
			record.Format = "dingrec"
		}
		return nil
	})
}

func inspect(file source) (Metadata, error) {
	var m Metadata
	f, err := file.open()
	if err != nil {
		return m, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	magic, err := r.Peek(8)
	if err != nil {
		return m, err
	}
	if file.format == "dingrec" {
		if string(magic) != encryptedMagic && string(magic) != legacyEncryptedMagic {
			return m, ErrFormat
		}
		return m, nil
	}
	if string(magic) != plainMagic && string(magic) != legacyPlainMagic {
		return m, ErrFormat
	}
	frames, err := readHeader(r, "", nil)
	if err != nil {
		return m, err
	}
	err = frames.read(r, &m)
	return m, err
}

func (s *Service) Import(paths []string) ([]string, error) {
	s.op.Lock()
	defer s.op.Unlock()
	if len(paths) > 256 {
		return nil, ErrFormat
	}
	groups := map[string][]source{}
	order := []string{}
	for _, path := range paths {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
		if ext != "dingrec" && ext != "events" && ext != "txt" {
			return nil, ErrFormat
		}
		identity, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !identity.Mode().IsRegular() {
			return nil, ErrFormat
		}
		src := source{path: path, part: 1, format: ext, identity: identity}
		name := path
		if ext != "txt" {
			if _, err := inspect(src); err != nil {
				return nil, err
			}
			if match := fileName.FindStringSubmatch(filepath.Base(path)); match != nil {
				name = ext + ":" + match[4]
				src.part, _ = strconv.Atoi(match[5])
				if src.part < 1 {
					return nil, ErrFormat
				}
			}
		}
		if _, ok := groups[name]; !ok {
			order = append(order, name)
		}
		if slices.ContainsFunc(groups[name], func(f source) bool { return f.part == src.part && f.path != src.path }) {
			return nil, errors.New("导入录制包含重复分段")
		}
		if !slices.ContainsFunc(groups[name], func(f source) bool { return f.path == src.path }) {
			groups[name] = append(groups[name], src)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed {
		return nil, ErrLocked
	}
	added := make(map[string][]source, len(groups))
	ids := make([]string, 0, len(groups))
	for _, name := range order {
		files := groups[name]
		slices.SortFunc(files, func(a, b source) int { return a.part - b.part })
		id := ""
		for key, existing := range s.imported {
			if slices.EqualFunc(existing, files, func(a, b source) bool { return a.path == b.path }) {
				id = key
				break
			}
		}
		if id == "" {
			id = randomID()
			added[id] = files
		}
		ids = append(ids, id)
	}
	if len(s.imported)+len(added) > 256 {
		return nil, errors.New("已达到导入列表上限")
	}
	for id, files := range added {
		s.imported[id] = files
	}
	return ids, nil
}

// Relocate registers an existing recordings directory selected in the native
// picker. It never moves files and does not change the active write location.
func (s *Service) Relocate(oldPath, replacement string) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	config := s.config
	blocked := s.closed || s.locked
	s.mu.Unlock()
	if blocked {
		return ErrLocked
	}
	idx := slices.Index(config.Roots, oldPath)
	if idx < 0 || !filepath.IsAbs(replacement) || filepath.Dir(replacement) == replacement {
		return ErrFormat
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		return errors.New("只能重新定位离线的历史目录")
	}
	active, _ := filepath.EvalSymlinks(s.rootFor(config.Config))
	if oldPath == active || oldPath == s.rootFor(config.Config) {
		return errors.New("请先修改当前录制保存目录")
	}
	canonical, err := filepath.EvalSymlinks(replacement)
	if err != nil {
		return err
	}
	if overlaps(canonical, s.logRoot) || overlaps(s.logRoot, canonical) || slices.Contains(config.Roots, canonical) {
		return ErrFormat
	}
	index := map[string]*libraryEntry{}
	if err := scanRoot(canonical, index); err != nil {
		return err
	}
	found := false
	for _, e := range index {
		found = found || (e.owned && len(e.main) > 0)
	}
	if !found {
		return errors.New("所选目录没有受管录制")
	}
	config.Roots = slices.Clone(config.Roots)
	config.Roots[idx] = canonical
	if err := s.persist(config); err != nil {
		return err
	}
	s.mu.Lock()
	s.config.Roots = config.Roots
	clear(s.plans)
	s.mu.Unlock()
	return nil
}
