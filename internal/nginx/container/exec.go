package container

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func output(cmd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, cmd, args...).CombinedOutput()
	out := strings.TrimSpace(string(b))
	if err != nil {
		return out, fmt.Errorf("%s %s：%w %s", cmd, strings.Join(args, " "), err, out)
	}
	return out, nil
}
