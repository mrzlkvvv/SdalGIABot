package logging

import (
	"log/slog"
	"os"
)

// TODO: also write to the daily service file and archive completed weeks.
func New(service string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", service)
}
