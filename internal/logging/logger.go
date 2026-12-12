package logging

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// New используется и короткоживущей пробой готовности, которая не меняет файлы.
func New(service string) *slog.Logger {
	return jsonLogger(service, os.Stdout)
}

func jsonLogger(service string, out io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(out, nil)).With("service", service)
}

type daily struct {
	dir, service string
	now          func() time.Time
	fallback     *slog.Logger
	mu           sync.Mutex
	file         *os.File
	date         string
}

func Run(service string, run func() error) error {
	logger, closeLogs, err := open(service)
	if err != nil {
		New(service).Error("open log failed", "error", err)
		return err
	}
	defer closeLogs()
	previous := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previous)
	logger.Info("service starting")
	err = run()
	if err != nil {
		logger.Error("service stopped", "error", err)
	} else {
		logger.Info("service stopped")
	}
	return err
}

func open(service string) (*slog.Logger, func(), error) {
	d := &daily{dir: "data/logs", service: service, now: time.Now, fallback: New(service)}
	if err := os.MkdirAll(d.dir, 0750); err != nil {
		return nil, nil, err
	}
	if err := d.rotate(); err != nil {
		return nil, nil, err
	}
	logger := jsonLogger(service, io.MultiWriter(os.Stdout, d))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			now := d.now()
			if err := d.archive(ctx, now); err != nil && ctx.Err() == nil {
				logger.Error("weekly archive failed", "error", err)
			}
			next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(next)):
				if err := d.rotate(); err != nil {
					d.fallback.Error("log rotation failed", "error", err)
				}
			}
		}
	}()
	return logger, func() {
		cancel()
		<-done
		d.mu.Lock()
		defer d.mu.Unlock()
		if err := d.file.Close(); err != nil {
			d.fallback.Error("log close failed", "error", err)
		}
	}, nil
}

// Проверяем дату и при записи, если таймер ещё не успел сработать.
func (d *daily) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var n int
	err := d.rotateLocked()
	if err == nil {
		n, err = d.file.Write(p)
	}
	if err != nil {
		d.fallback.Error("log write failed", "error", err)
	}
	return n, err
}

func (d *daily) rotate() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rotateLocked()
}

func (d *daily) rotateLocked() error {
	date := d.now().Format(time.DateOnly)
	if d.date == date {
		return nil
	}
	name := filepath.Join(d.dir, d.service+"-"+date+".log")
	file, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	if d.file != nil {
		if err := d.file.Close(); err != nil {
			d.fallback.Error("log close failed", "error", err)
		}
	}
	d.file, d.date = file, date
	return nil
}
