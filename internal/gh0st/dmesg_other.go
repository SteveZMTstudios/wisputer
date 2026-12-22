//go:build !linux

package gh0st

import (
	"context"
	"errors"
	"time"

	"wisputer/internal/runner"
)

func readKernelLogBuffer(ctx context.Context, r runner.Runner) ([]byte, error) {
	if r == nil {
		r = runner.OS{}
	}
	res := r.Run(ctx, runner.Request{Path: "/usr/bin/dmesg", Args: []string{"--color=never"}, Timeout: 5 * time.Second})
	if res.Err != nil || res.ExitCode != 0 {
		if res.Err != nil {
			return res.Stdout, res.Err
		}
		if len(res.Stderr) > 0 {
			return res.Stdout, errors.New(runner.Line(res.Stderr))
		}
		return res.Stdout, errors.New("dmesg failed")
	}
	return res.Stdout, nil
}
