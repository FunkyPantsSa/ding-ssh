package sshx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadConfirmation(t *testing.T) {
	for _, web := range []bool{false, true} {
		t.Run(map[bool]string{false: "desktop", true: "browser"}[web], func(t *testing.T) {
			f := newResumeFixture(t, "upload", false)
			src, dst := filepath.Join(f.source, "same.txt"), filepath.Join(f.target, "same.txt")
			remote := remoteTestPath(dst)
			writeFile(t, src, []byte("new"))
			expected, err := f.m.SftpUploadTarget("s", remote)
			if err != nil || expected != nil {
				t.Fatal(expected, err)
			}
			send := func() error {
				if web {
					return f.m.SftpUploadReader(context.Background(), "s", remote, 3, strings.NewReader("new"), expected)
				}
				if expected == nil {
					return f.m.SftpUpload("s", src, remote)
				}
				return f.m.SftpUploadChecked("s", src, remote, expected)
			}
			writeFile(t, dst, []byte("old"))
			if err = send(); err == nil {
				t.Fatal("unconfirmed overwrite")
			}
			assertFileContent(t, dst, []byte("old"))
			expected, err = f.m.SftpUploadTarget("s", remote)
			if err != nil || expected == nil {
				t.Fatal(err)
			}
			writeFile(t, dst, []byte("changed"))
			if err = send(); !errors.Is(err, ErrEntryChanged) {
				t.Fatal(err)
			}
			assertFileContent(t, dst, []byte("changed"))
			expected, err = f.m.SftpUploadTarget("s", remote)
			if err != nil {
				t.Fatal(err)
			}
			if err = send(); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, dst, []byte("new"))
			if err = os.Remove(dst); err != nil {
				t.Fatal(err)
			}
			expected = nil
			if err = send(); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, dst, []byte("new"))
		})
	}
}

func TestUploadRejectsLateArrivalAndDirectoryMerge(t *testing.T) {
	f := newResumeFixture(t, "upload", true)
	dir := filepath.Join(f.target, "folder")
	src := filepath.Join(f.source, "folder")
	writeFile(t, filepath.Join(src, "file"), []byte("incoming"))
	dst := filepath.Join(dir, "file")
	writeFile(t, dst, []byte("keep"))
	if _, err := f.m.SftpUploadFolder("s", src, f.req.RemoteDir); err == nil {
		t.Fatal("unconfirmed folder merge")
	}
	client, err := f.m.SftpClient("s")
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, "stage")
	writeFile(t, temp, []byte("incoming"))
	if err = publishUpload(client, remoteTestPath(temp), remoteTestPath(dst), nil); err == nil {
		t.Fatal("late arrival overwritten")
	}
	assertFileContent(t, dst, []byte("keep"))
}
