package sshx

import (
	"bufio"
	"bytes"
	"context"
	"ding-ssh/internal/i18n"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"

	"golang.org/x/crypto/ssh"
)

// 采集间隔在测试中可以临时缩短；生产值：前台 3s / 后台 10s。
var (
	sysInfoIntervalActive = 3 * time.Second
	sysInfoIntervalIdle   = 10 * time.Second
)

const (
	sysInfoCollectTimeout = 8 * time.Second
	sysInfoMaxAttempts    = 2
)

// 采集是 3s/10s 一轮的周期任务：每轮细节与持续失败都必须采样限流。
var (
	sysInfoRoundLog = logx.NewSampler(0, 10*time.Second) // 每轮解析摘要
	sysInfoErrLog   = logx.NewSampler(0, 30*time.Second) // 持续失败/降级告警
)

// 明确用 sh -c 执行；段落失败不影响后续（各命令独立 2>/dev/null）。
// 不使用 head，避免 SIGPIPE 在个别 shell/pipefail 下中断整段脚本。
const sysInfoScript = `
echo '---CONFIG---'
. /etc/os-release 2>/dev/null; printf '%s\n' "$PRETTY_NAME"; uname -m; getconf _NPROCESSORS_ONLN
echo '---TOP---'
LC_ALL=C TERM=dumb top -b -d 0.5 -n 2 -w 512 2>/dev/null
echo '---DISK---'
LC_ALL=C df -k -P -T 2>/dev/null
echo '---MOUNTS---'
cat /proc/self/mountinfo 2>/dev/null
echo '---NET---'
LC_ALL=C cat /proc/net/dev 2>/dev/null
echo '---IP---'
LC_ALL=C ip -o -4 addr show 2>/dev/null || LC_ALL=C ip -4 -o addr 2>/dev/null || true
echo '---UP---'
LC_ALL=C cat /proc/uptime 2>/dev/null
`

type netSample struct {
	rx, tx uint64
	at     time.Time
}

type cpuSample struct {
	total, idle uint64
}

// SysInfoCollector 在独立无 PTY Session 上周期性采集系统指标。
type SysInfoCollector struct {
	refresh       chan struct{}
	realtime      func() bool
	sessionID     string
	session       *Session
	sampledClient *ssh.Client // last transport sampled by the collector loop
	onSnap        func(models.SysInfoSnapshot)
	onError       func(string)

	mu       sync.Mutex
	running  bool
	stopFn   context.CancelFunc
	wg       sync.WaitGroup
	idle     bool
	prevNet  map[string]netSample
	prevCPU  *cpuSample
	lastGood *models.SysInfoSnapshot // 最近一次有效快照，供短暂失败时保留展示

	collectFn func(context.Context) // 测试钩子：替换远端采集，验证轮询节奏
}

func newSysInfoCollector(sessionID string, session *Session, onSnap func(models.SysInfoSnapshot), onError func(string)) *SysInfoCollector {
	logx.Debugf("[sshx] 创建系统指标采集器: session=%s activeInterval=%s idleInterval=%s",
		sessionID, sysInfoIntervalActive, sysInfoIntervalIdle)
	return &SysInfoCollector{
		sessionID: sessionID,
		session:   session,
		onSnap:    onSnap,
		onError:   onError,
		prevNet:   make(map[string]netSample),
		refresh:   make(chan struct{}, 1),
	}
}

func (c *SysInfoCollector) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		// A newly opened subscriber needs a fresh snapshot even in one-shot mode.
		c.requestRefresh()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.stopFn = cancel
	c.running = true
	c.wg.Add(1)
	go c.loop(ctx)
	logx.Infof("[sshx] 系统指标采集已启动: session=%s activeInterval=%s idleInterval=%s",
		c.sessionID, sysInfoIntervalActive, sysInfoIntervalIdle)
	return nil
}

func (c *SysInfoCollector) requestRefresh() {
	select {
	case c.refresh <- struct{}{}:
	default:
	}
}

func (c *SysInfoCollector) Stop() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.running = false
	if c.stopFn != nil {
		c.stopFn()
	}
	c.mu.Unlock()
	c.wg.Wait()
	logx.Infof("[sshx] 系统指标采集已停止: session=%s", c.sessionID)
}

func (c *SysInfoCollector) SetIdle(idle bool) {
	c.mu.Lock()
	c.idle = idle
	c.mu.Unlock()
}

func (c *SysInfoCollector) collect(ctx context.Context) {
	if c.collectFn != nil {
		c.collectFn(ctx)
		return
	}
	c.collectOnce(ctx)
}

func (c *SysInfoCollector) loop(ctx context.Context) {
	defer c.wg.Done()
	c.collect(ctx)
	for {
		c.mu.Lock()
		idle := c.idle
		c.mu.Unlock()
		interval := sysInfoIntervalActive
		if idle {
			interval = sysInfoIntervalIdle
		}
		select {
		case <-ctx.Done():
			return
		case <-c.refresh:
			c.collect(ctx)
		case <-time.After(interval):
			if c.realtime != nil && !c.realtime() {
				continue
			}
			c.collect(ctx)
		}
	}
}

func (s *Session) metricsClient() *ssh.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.closing || s.discarded {
		return nil
	}
	return s.client
}

func (c *SysInfoCollector) collectOnce(ctx context.Context) {
	client := c.session.metricsClient()
	if client == nil {
		return
	}
	if c.sampledClient != client {
		c.sampledClient = client
		c.prevNet = make(map[string]netSample)
		c.prevCPU = nil
		c.lastGood = nil
	}
	var raw string
	var lastErr error
	start := time.Now()
	for attempt := 0; attempt < sysInfoMaxAttempts; attempt++ {
		if ctx.Err() != nil {
			return
		}
		if attempt > 0 {
			logx.Debugf("[sshx] 系统指标采集重试: session=%s attempt=%d err=%v", c.sessionID, attempt, lastErr)
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
		if c.session.metricsClient() != client {
			return
		}
		out, err := c.runRemoteScript(ctx, client)
		if ctx.Err() != nil || c.session.metricsClient() != client {
			return
		}
		if strings.TrimSpace(out) != "" {
			raw = out
			lastErr = err // 非零退出但有 stdout 时仍解析
			if attempt > 0 {
				logx.Warnf("[sshx] 系统指标采集重试后成功: session=%s attempt=%d", c.sessionID, attempt)
			}
			break
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("%s", i18n.T("远程无输出"))
		}
	}

	if strings.TrimSpace(raw) == "" {
		msg := i18n.T("无法采集指标（远程无输出，可能非 Linux）")
		if lastErr != nil {
			msg = fmt.Sprintf(i18n.T("无法采集指标: %v"), lastErr)
		}
		c.emitSoftError(msg)
		return
	}

	snap, cpuRaw, counters, ips := parseSysInfoLoose(raw)
	snap.SessionID = c.sessionID
	snap.CollectedAt = time.Now().UnixMilli()
	// CPU and memory come exclusively from top.
	_ = cpuRaw
	snap.NetIfaces = c.ratesFromCounters(counters, ips)
	logx.DebugSampled(sysInfoRoundLog,
		"[sshx] 系统指标采集轮次: session=%s rawBytes=%d os=%q arch=%s cpuCount=%d memTotalMB=%d disks=%d ifaces=%d top=%v elapsed=%s",
		c.sessionID, len(raw), snap.OSName, snap.Architecture, snap.CPUCount, snap.MemTotalMB,
		len(snap.DiskUsage), len(snap.NetIfaces), snap.TopAvailable, time.Since(start))

	hasData := snap.MemTotalMB > 0 || len(snap.DiskUsage) > 0 || len(snap.NetIfaces) > 0 || cpuRaw != nil
	if !hasData {
		msg := i18n.T("部分指标暂不可用")
		if lastErr != nil {
			msg = fmt.Sprintf("%s（%v）", msg, lastErr)
		}
		c.emitSoftError(msg)
		return
	}

	// 有有效数据则清除瞬时错误；exit code / stderr 不阻断 partial
	snap.Error = ""
	if !snap.TopAvailable {
		snap.Error = i18n.T("top 输出不可用或格式不支持（需要 Linux procps top）；磁盘数据独立展示")
	}
	c.mu.Lock()
	cp := snap
	c.lastGood = &cp
	c.mu.Unlock()

	if c.onSnap != nil {
		c.onSnap(snap)
	}
}

// runRemoteScript 在独立 exec 通道上用 sh -c 跑采集脚本（不占用主 PTY）。
func (c *SysInfoCollector) runRemoteScript(ctx context.Context, client *ssh.Client) (string, error) {
	start := time.Now()
	sess, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf(i18n.T("创建采集会话失败: %w"), err)
	}
	defer sess.Close()

	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	done := make(chan error, 1)
	go func() {
		// 固定 sh，避免用户 login shell（fish/csh 等）解析差异
		done <- sess.Run("sh -c " + shellSingleQuote(sysInfoScript))
	}()

	var runErr error
	select {
	case runErr = <-done:
	case <-ctx.Done():
		_ = sess.Close()
		runErr = ctx.Err()
		<-done
	case <-time.After(sysInfoCollectTimeout):
		_ = sess.Close()
		runErr = fmt.Errorf("%s", i18n.T("采集超时"))
		<-done
		logx.WarnSampled(sysInfoErrLog, "[sshx] 系统指标采集超时: session=%s timeout=%s", c.sessionID, sysInfoCollectTimeout)
	}

	out := stdout.String()
	logx.Debugf("[sshx] 系统采集脚本执行结束: session=%s stdoutBytes=%d stderrBytes=%d elapsed=%s err=%v",
		c.sessionID, len(out), stderr.Len(), time.Since(start), runErr)
	// stderr 仅作补充诊断，绝不因 stderr/非零退出丢弃已有 stdout
	if strings.TrimSpace(out) == "" && stderr.Len() > 0 {
		errMsg := strings.TrimSpace(stderr.String())
		if len(errMsg) > 120 {
			errMsg = errMsg[:120] + "…"
		}
		if runErr != nil {
			return "", fmt.Errorf("%v; stderr: %s", runErr, errMsg)
		}
		return "", fmt.Errorf("stderr: %s", errMsg)
	}
	return out, runErr
}

// emitSoftError 短暂失败时保留上次成功快照，避免状态栏被「空错误包」盖掉。
func (c *SysInfoCollector) emitSoftError(msg string) {
	c.mu.Lock()
	prev := c.lastGood
	c.mu.Unlock()
	logx.WarnSampled(sysInfoErrLog, "[sshx] 系统指标采集降级: session=%s keepLastSnapshot=%v reason=%s",
		c.sessionID, prev != nil, msg)
	if prev != nil {
		snap := *prev
		snap.Error = msg
		if c.onSnap != nil {
			c.onSnap(snap)
		}
		return
	}
	if c.onError != nil {
		c.onError(msg)
	}
}

func (c *SysInfoCollector) diffCPU(cur *cpuSample) float64 {
	if cur == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.prevCPU
	c.prevCPU = cur
	if prev == nil || cur.total <= prev.total {
		return 0
	}
	dt := float64(cur.total - prev.total)
	di := float64(cur.idle - prev.idle)
	if dt <= 0 {
		return 0
	}
	u := (1 - di/dt) * 100
	if u < 0 {
		u = 0
	}
	if u > 100 {
		u = 100
	}
	return u
}

func (c *SysInfoCollector) ratesFromCounters(counters []netCounter, ips map[string]string) []models.NetIface {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	// 合并：/proc/net/dev 计数 + 仅出现在 ip addr 中的网卡（保证带 IP 的物理口不被漏）
	byName := make(map[string]netCounter, len(counters)+len(ips))
	for _, n := range counters {
		byName[n.name] = n
	}
	for name := range ips {
		if name == "" || name == "lo" {
			continue
		}
		if _, ok := byName[name]; !ok {
			byName[name] = netCounter{name: name}
		}
	}

	ranked := rankNetIfaces(byName, ips)
	out := make([]models.NetIface, 0, len(ranked))
	for _, n := range ranked {
		item := models.NetIface{Name: n.name, IP: ips[n.name]}
		if prev, ok := c.prevNet[n.name]; ok {
			dt := now.Sub(prev.at).Seconds()
			if dt > 0.2 {
				if n.rx >= prev.rx {
					item.RxMbps = float64(n.rx-prev.rx) * 8 / dt / 1e6
				}
				if n.tx >= prev.tx {
					item.TxMbps = float64(n.tx-prev.tx) * 8 / dt / 1e6
				}
			}
		}
		c.prevNet[n.name] = netSample{rx: n.rx, tx: n.tx, at: now}
		out = append(out, item)
	}
	return out
}

type netCounter struct {
	name   string
	rx, tx uint64
}

// parseSysInfoLoose 分段解析，单段失败不影响其他段。
func parseSysInfoLoose(raw string) (models.SysInfoSnapshot, *cpuSample, []netCounter, map[string]string) {
	var snap models.SysInfoSnapshot
	section := func(name string) string {
		parts := strings.SplitN(raw, "---"+name+"---", 2)
		if len(parts) < 2 {
			return ""
		}
		body := parts[1]
		if i := strings.Index(body, "---"); i >= 0 {
			body = body[:i]
		}
		return body
	}

	cpuRaw := parseCPUStat(section("CPU"))
	snap.MemUsedMB, snap.MemTotalMB = parseMeminfo(section("MEM"))
	config := strings.Split(strings.TrimSpace(section("CONFIG")), "\n")
	if len(config) >= 3 {
		snap.OSName = config[0]
		snap.Architecture = config[1]
		snap.CPUCount, _ = strconv.Atoi(config[2])
	}
	snap.DiskUsage = parseDisk(section("DISK"))
	snap.DiskIncomplete = strings.TrimSpace(section("DISK")) == ""
	for i := range snap.DiskUsage {
		d := &snap.DiskUsage[i]
		if d.FSType == "btrfs" || d.FSType == "zfs" || !knownFilesystem(d.FSType) {
			d.Uncertain = true
			snap.DiskIncomplete = true
		}
	}
	counters := parseNetRaw(section("NET"))
	ips := parseIPAddr(section("IP"))
	snap.Uptime = parseUptime(section("UP"))
	parseTop(section("TOP"), &snap)
	return snap, cpuRaw, counters, ips
}

func parseCPUStat(s string) *cpuSample {
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		// cpu user nice system idle iowait irq softirq steal ...
		if len(fields) < 5 {
			return nil
		}
		var total uint64
		for i := 1; i < len(fields); i++ {
			total += parseUint(fields[i])
		}
		idle := parseUint(fields[4])
		if len(fields) > 5 {
			idle += parseUint(fields[5]) // iowait
		}
		return &cpuSample{total: total, idle: idle}
	}
	return nil
}

func parseMeminfo(s string) (used, total uint64) {
	var memTotal, memAvailable, memFree, buffers, cached uint64
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v := parseUint(fields[1]) // kB
		switch fields[0] {
		case "MemTotal:":
			memTotal = v
		case "MemAvailable:":
			memAvailable = v
		case "MemFree:":
			memFree = v
		case "Buffers:":
			buffers = v
		case "Cached:":
			cached = v
		}
	}
	if memTotal == 0 {
		return 0, 0
	}
	total = memTotal / 1024
	if memAvailable > 0 {
		used = (memTotal - memAvailable) / 1024
	} else {
		used = (memTotal - memFree - buffers - cached) / 1024
	}
	return used, total
}

func knownFilesystem(fs string) bool {
	switch fs {
	case "ext2", "ext3", "ext4", "xfs", "vfat", "exfat", "ntfs", "ntfs3", "f2fs", "jfs", "reiserfs", "nfs", "nfs4", "cifs", "smb3", "sshfs", "fuse.sshfs", "ceph", "glusterfs":
		return true
	}
	return false
}

func parseDisk(s string) []models.DiskInfo {
	var out []models.DiskInfo
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || strings.Contains(line, "Filesystem") {
			continue
		}
		typed := len(f) >= 7
		offset := 0
		fs := ""
		if typed {
			offset = 1
			fs = f[1]
		}
		device := f[0]
		switch fs {
		case "tmpfs", "devtmpfs", "proc", "sysfs", "overlay", "squashfs", "devpts", "cgroup", "cgroup2", "tracefs", "securityfs", "debugfs", "pstore", "hugetlbfs", "mqueue", "fusectl", "autofs", "ramfs":
			continue
		}
		mount := strings.Join(f[5+offset:], " ")
		if strings.HasPrefix(mount, "/proc") || strings.HasPrefix(mount, "/sys") || device == "tmpfs" || device == "overlay" || device == "devtmpfs" {
			continue
		}
		identity := device + "|" + mount
		if seen[identity] {
			continue
		}
		seen[identity] = true
		total := parseUint(f[1+offset])
		used := parseUint(f[2+offset])
		if total == 0 {
			continue
		}
		pct, _ := strconv.ParseFloat(strings.TrimSuffix(f[4+offset], "%"), 64)
		network := strings.Contains(device, ":") || strings.HasPrefix(device, "//")
		switch fs {
		case "nfs", "nfs4", "cifs", "smb3", "sshfs", "fuse.sshfs", "ceph", "glusterfs":
			network = true
		}
		out = append(out, models.DiskInfo{MountPoint: mount, Device: device, FSType: fs, Network: network, TotalGB: total / (1024 * 1024), UsedGB: used / (1024 * 1024), TotalBytes: total * 1024, UsedBytes: used * 1024, UsagePct: pct})
	}
	return out
}

const netIfaceSoftCap = 64 // K8s 节点虚拟网卡极多，需足够上限以免漏掉 ens*/eth*

func parseNetRaw(s string) []netCounter {
	var out []netCounter
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "Inter-") || strings.HasPrefix(line, "face") {
			continue
		}
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		out = append(out, netCounter{name: name, rx: parseUint(fields[0]), tx: parseUint(fields[8])})
	}
	return out
}

// rankNetIfaces 排序并裁剪：物理口/带 IP 优先，过滤海量 veth 噪声，避免 ens18 等被截掉。
func rankNetIfaces(byName map[string]netCounter, ips map[string]string) []netCounter {
	type scored struct {
		n netCounter
		p int
	}
	list := make([]scored, 0, len(byName))
	for _, n := range byName {
		ip := ips[n.name]
		pri := netIfacePriority(n.name, ip != "")
		// 纯虚拟口且无 IP：默认丢弃，避免上百个 veth 挤爆列表
		if pri >= 90 && ip == "" {
			continue
		}
		list = append(list, scored{n: n, p: pri})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].p != list[j].p {
			return list[i].p < list[j].p
		}
		return list[i].n.name < list[j].n.name
	})
	if len(list) > netIfaceSoftCap {
		list = list[:netIfaceSoftCap]
	}
	out := make([]netCounter, len(list))
	for i, s := range list {
		out[i] = s.n
	}
	return out
}

// netIfacePriority 越小越优先展示。
func netIfacePriority(name string, hasIP bool) int {
	n := strings.ToLower(name)
	virtualNoise := strings.HasPrefix(n, "veth") ||
		strings.HasPrefix(n, "cali") ||
		strings.HasPrefix(n, "flannel") ||
		strings.HasPrefix(n, "cni") ||
		strings.HasPrefix(n, "nodelocaldns") ||
		strings.HasPrefix(n, "tunl") ||
		strings.HasPrefix(n, "ip6tnl") ||
		strings.HasPrefix(n, "sit") ||
		strings.HasPrefix(n, "gre") ||
		strings.HasPrefix(n, "gretap") ||
		strings.HasPrefix(n, "erspan") ||
		strings.HasPrefix(n, "dummy")
	physical := strings.HasPrefix(n, "ens") ||
		strings.HasPrefix(n, "enp") ||
		strings.HasPrefix(n, "eno") ||
		strings.HasPrefix(n, "eth") ||
		strings.HasPrefix(n, "wlan") ||
		strings.HasPrefix(n, "wlp") ||
		strings.HasPrefix(n, "bond") ||
		strings.HasPrefix(n, "em")
	bridgeOrVirt := strings.HasPrefix(n, "br") ||
		n == "docker0" ||
		n == "cni0" ||
		strings.HasPrefix(n, "virbr") ||
		strings.HasPrefix(n, "kube-") ||
		strings.HasPrefix(n, "ovn")

	switch {
	case physical && hasIP:
		return 0
	case physical:
		return 1
	case hasIP && !virtualNoise:
		return 2
	case bridgeOrVirt && hasIP:
		return 3
	case hasIP:
		return 4
	case bridgeOrVirt:
		return 5
	case virtualNoise:
		return 90
	default:
		return 50
	}
}

// parseIPAddr 解析 `ip -o -4 addr`：2: eth0    inet 10.0.0.1/24 ...
func parseIPAddr(s string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		// index name family addr
		name := strings.TrimSuffix(fields[1], ":")
		var ip string
		for i, f := range fields {
			if f == "inet" && i+1 < len(fields) {
				ip = fields[i+1]
				if j := strings.Index(ip, "/"); j > 0 {
					ip = ip[:j]
				}
				break
			}
		}
		if name != "" && name != "lo" && ip != "" {
			if _, exists := out[name]; !exists {
				out[name] = ip
			}
		}
	}
	return out
}

func parseUptime(s string) string {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) == 0 {
		return ""
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return strings.TrimSpace(s)
	}
	d := time.Duration(sec) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("up %d days, %d:%02d", days, hours, mins)
	}
	return fmt.Sprintf("up %d:%02d", hours, mins)
}

func parseUint(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

// shellSingleQuote 生成适合 sh -c 的单引号包裹串。
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
