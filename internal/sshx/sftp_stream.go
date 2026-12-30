package sshx

import (
	"context"
	"errors"
	"io"
	"path"

	"ding-ssh/internal/models"
)

// SftpUploadReader streams browser uploads through the existing progress,
// cancellation and atomic-publication machinery without a local staging file.
func (m *Manager) SftpUploadReader(ctx context.Context, sessionID, remotePath string, size int64, reader io.Reader, expected *models.SFTPEntry) error {
	client, err := m.SftpClient(sessionID)
	if err != nil {
		return err
	}
	if err = client.MkdirAll(path.Dir(remotePath)); err != nil {
		return err
	}
	if err = checkUploadTarget(client, remotePath, expected); err != nil {
		return err
	}
	temp, dst, err := openRemoteTempFile(client, remotePath)
	if err != nil {
		return err
	}
	defer dst.Close()
	committed := false
	defer func() {
		if !committed {
			_ = client.Remove(temp)
		}
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	transfer := m.registerTransfer(sessionID, "upload", path.Base(remotePath), cancel)
	defer m.unregisterTransfer(transfer)
	ctx = context.WithValue(ctx, transferContextKey{}, transfer.id)
	err = m.streamTransfer(ctx, sessionID, "upload", path.Base(remotePath), size, reader.Read, dst.Write)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = dst.Close(); err != nil {
		return err
	}
	if err = publishUpload(client, temp, remotePath, expected); err != nil {
		return err
	}
	committed = true
	m.cache.InvalidateForSession(sessionID, parentDir(remotePath))
	return nil
}

// SftpDownloadWriter writes to an HTTP response with bounded memory. prepare
// runs after the remote file is opened, before response headers are committed.
func (m *Manager) SftpDownloadWriter(ctx context.Context, sessionID, remotePath string, writer io.Writer, prepare func(int64)) error {
	client, err := m.SftpClient(sessionID)
	if err != nil {
		return err
	}
	src, err := client.Open(remotePath)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("select a file for download")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	transfer := m.registerTransfer(sessionID, "download", path.Base(remotePath), cancel)
	defer m.unregisterTransfer(transfer)
	ctx = context.WithValue(ctx, transferContextKey{}, transfer.id)
	if prepare != nil {
		prepare(info.Size())
	}
	return m.streamTransfer(ctx, sessionID, "download", path.Base(remotePath), info.Size(), src.Read, writer.Write)
}
