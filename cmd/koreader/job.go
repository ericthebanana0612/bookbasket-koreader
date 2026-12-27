package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type JobProgress struct {
	Phase string `json:"phase"`
	Bytes int64  `json:"bytes,omitempty"`
	Total int64  `json:"total,omitempty"`
}

func jobContext(timeout int) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	prefix := os.Getenv("BOOKBASKET_JOB_PREFIX")
	if prefix != "" {
		go func() {
			timer := time.NewTicker(200 * time.Millisecond)
			defer timer.Stop()
			for {
				if _, err := os.Stat(prefix + ".cancel"); err == nil {
					cancel()
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
			}
		}()
	}
	return ctx, cancel
}

func publishProgress(p JobProgress) {
	prefix := os.Getenv("BOOKBASKET_JOB_PREFIX")
	if prefix == "" {
		return
	}
	data, err := json.Marshal(p)
	if err != nil {
		return
	}
	if err := os.WriteFile(prefix+".progress.part", data, 0600); err == nil {
		_ = os.Rename(prefix+".progress.part", prefix+".progress")
	}
}

type progressWriter struct {
	phase        string
	total, bytes int64
	last         time.Time
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.bytes += int64(len(p))
	if time.Since(w.last) >= 500*time.Millisecond || w.bytes >= w.total {
		publishProgress(JobProgress{Phase: w.phase, Bytes: w.bytes, Total: w.total})
		w.last = time.Now()
	}
	return len(p), nil
}

func jobError(ctx context.Context, err error) error {
	if ctx.Err() == context.Canceled {
		return fmt.Errorf("operation cancelled")
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("operation timed out")
	}
	return err
}
