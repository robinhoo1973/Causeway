// Package dataplane embeds sing-box as an in-process data plane.
package dataplane

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
)

const EmbeddedVersion = "1.14.6"

func loadOptions(path string) (option.Options, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return option.Options{}, fmt.Errorf("read config: %w", err)
	}
	ctx := Context()
	options, err := sjson.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		return option.Options{}, fmt.Errorf("decode config: %w", err)
	}
	return options, nil
}

func newBox(path string) (*box.Box, error) {
	options, err := loadOptions(path)
	if err != nil {
		return nil, err
	}
	ctx := Context()
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		return nil, fmt.Errorf("create sing-box: %w", err)
	}
	return instance, nil
}

// Check parses and constructs the data plane without starting TUN/listeners.
// It is used by the UI's "test" action.
func Check(path string) error {
	instance, err := newBox(path)
	if err != nil {
		return err
	}
	return instance.Close()
}

// Run starts the embedded sing-box data plane and blocks until SIGINT/SIGTERM.
func Run(path string) error {
	instance, err := newBox(path)
	if err != nil {
		return err
	}
	if err := instance.Start(); err != nil {
		_ = instance.Close()
		return fmt.Errorf("start sing-box: %w", err)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	select {
	case <-signals:
	case <-time.After(100 * 365 * 24 * time.Hour):
	}
	return instance.Close()
}
