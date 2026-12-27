package dcc

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// DownloadContext is a deadline-aware version of the original DCC data loop.
// Existing callers of Download retain their original behaviour.
func (download Download) DownloadContext(ctx context.Context, writer io.Writer) error {
	if download.Size <= 0 {
		return fmt.Errorf("invalid transfer size")
	}
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(download.IP, download.Port))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	buf := make([]byte, 4096)
	remaining := download.Size
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		deadline := time.Now().Add(readTimeout)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		if err := conn.SetReadDeadline(deadline); err != nil {
			return err
		}
		cap := int64(len(buf))
		if remaining < cap {
			cap = remaining
		}
		n, readErr := conn.Read(buf[:int(cap)])
		if n > 0 {
			nWritten, err := writer.Write(buf[:n])
			if err != nil {
				return err
			}
			if nWritten != n {
				return io.ErrShortWrite
			}
			remaining -= int64(n)
		}
		if remaining == 0 {
			return nil
		}
		if readErr != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			if readErr == io.EOF {
				return ErrMissingBytes
			}
			return readErr
		}
	}
	return nil
}
