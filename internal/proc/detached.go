package proc

import (
	"fmt"
	"os/exec"
)

// DetachedSpec 描述一个独立于父进程生命期的外部启动请求（如系统终端逃生舱）。
// 不接入 Job Object/PGID 随父进程销毁，确保用户打开的终端可独立继续运行。
type DetachedSpec struct {
	Path string
	Args []string
	Dir  string
	Env  []string
}

// DetachedLauncher 抽象脱离父进程生命周期的一次性启动器，便于单测替换。
type DetachedLauncher interface {
	LaunchDetached(spec DetachedSpec) error
}

// OSDetachedLauncher 是基于 os/exec 的默认实现，启动后立即 Release 句柄。
type OSDetachedLauncher struct{}

// NewOSDetachedLauncher 创建默认系统进程脱离启动器。
func NewOSDetachedLauncher() DetachedLauncher {
	return OSDetachedLauncher{}
}

func (OSDetachedLauncher) LaunchDetached(spec DetachedSpec) error {
	if spec.Path == "" {
		return fmt.Errorf("proc: detached executable path is empty")
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("proc: start detached %s: %w", spec.Path, err)
	}
	_ = cmd.Process.Release()
	return nil
}
