package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func registerScheme(exe string) error {
	for _, args := range windowsRegCommands(exe) {
		if err := reg(args...); err != nil {
			return err
		}
	}
	return nil
}

func unregisterScheme() error {
	return reg("delete", windowsKey, "/f")
}

func reg(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "reg.exe", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}
