package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

type probeEvent struct {
	Type    string
	Reason  string
	Attempt int
	Planned int `json:"planned_ms"`
}

type handoffProbe struct {
	handoffTiming
	mode   string
	launch time.Time
	retry  probeEvent
}

// 版本和登录只返回本地桩。真实启动夹具后，业务事件仍由 Codex 适配器解析。
func (p *handoffProbe) Run(ctx context.Context, s proc.Spec) (proc.Result, error) {
	switch s.Args[0] {
	case "--version":
		_, err := io.WriteString(s.Stdout, "codex-cli fixture")
		return proc.Result{Exited: true}, err
	case "login":
		return proc.Result{Exited: true}, nil
	case "exec":
	default:
		return proc.Result{}, fmt.Errorf("意外命令 %q", s.Args[0])
	}
	p.launch = time.Now()
	child, err := proc.NewOSStarter().Start(ctx, proc.Spec{Path: s.Path, Dir: s.Dir, Args: []string{p.mode}, CeilingTimeout: 10 * time.Second})
	if err != nil {
		return proc.Result{}, err
	}
	p.started = time.Now()
	defer child.Stdout().Close()
	defer child.Stderr().Close()
	stderr := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, child.Stderr()); stderr <- err }()
	_, sendErr := io.Copy(child.Stdin(), s.Stdin)
	closeErr := child.Stdin().Close()
	scan := bufio.NewScanner(child.Stdout())
	var readErr error
	for scan.Scan() {
		var e probeEvent
		if readErr = json.Unmarshal(scan.Bytes(), &e); readErr != nil {
			break
		}
		switch e.Type {
		case "probe.retry":
			p.retryStart = time.Now()
			p.retry = e
		case "probe.resumed":
			p.retryEnd = time.Now()
		default:
			_, readErr = fmt.Fprintln(s.Stdout, scan.Text())
		}
		if readErr != nil {
			break
		}
	}
	result, waitErr := child.Wait()
	return result, errors.Join(sendErr, closeErr, readErr, scan.Err(), waitErr, <-stderr)
}

func TestHandoffStartupProbe(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	bin := filepath.Join(t.TempDir(), "probe.exe")
	var diag bytes.Buffer
	if res, err := proc.NewOSRunner().Run(ctx, proc.Spec{Path: "go", Args: []string{"build", "-o", bin, "./testdata/handoffprobe"}, Stderr: &diag, CeilingTimeout: time.Minute}); err != nil || res.ExitCode != 0 {
		t.Fatalf("构建夹具 %v %v %s", res, err, diag.String())
	}
	for _, mode := range []string{"retry", "silent", "no-ready", "open-retry"} {
		t.Run(mode, func(t *testing.T) {
			runParallel(t)
			repo, sha := makeGitRepoFixture(t)
			out := t.TempDir()
			task := workflow.Task{BaseSHA: sha, Brief: "读取 hello.txt", Acceptance: "hello"}
			if err := writeAtomicJSON(filepath.Join(out, "task.json"), task); err != nil {
				t.Fatal(err)
			}
			manager := workspace.NewGitManager(proc.NewOSRunner())
			begin := time.Now()
			ws, err := manager.Prepare(ctx, repo, out, newHandoffID(), task)
			prepared := time.Now()
			if err != nil {
				t.Fatal(err)
			}
			p := &handoffProbe{mode: mode}
			result, err := executor.NewCodex(p).Invoke(ctx, executor.InvokeRequest{
				Profile: executor.AgentProfile{Command: bin}, WorkDir: ws.BuilderDir(), Prompt: task.Brief, Role: workflow.RoleBuilder,
				OnEvent: func(e executor.StreamEvent) { p.observe(time.Now(), e) },
			})
			if err != nil || strings.TrimSpace(result.Text) != "hello" {
				t.Fatalf("交接失败 %v %q", err, result.Text)
			}
			if p.started.IsZero() || p.first.Before(p.started) {
				t.Fatalf("启动或首输出缺失或乱序 %+v", p)
			}
			ready := timingText(elapsedBetween(p.started, p.ready))
			total := timingText(elapsedBetween(p.ready, p.first))
			wait := timingText(p.responseWait())
			if mode == "no-ready" {
				if !p.ready.IsZero() || ready != "未知" || total != "未知" {
					t.Fatalf("缺失就绪信号却给出了就绪分段 %+v", p)
				}
			} else if ready == "未知" || total == "未知" {
				t.Fatalf("就绪事件缺失或乱序 %+v", p)
			}
			if mode == "open-retry" || mode == "no-ready" {
				if wait != "未知" {
					t.Fatalf("无法拆分的响应等待应为未知，得到 %s", wait)
				}
			} else if wait == "未知" {
				t.Fatal("完整信号未给出响应等待")
			}
			retry := "未知"
			if mode == "retry" || mode == "open-retry" {
				if p.retryStart.Before(p.ready) || p.retryStart.After(p.first) || p.retry.Reason != "busy" || p.retry.Attempt != 2 || p.retry.Planned != 20 {
					t.Fatalf("退避信号异常 %+v", p)
				}
				actual := timingText(p.retryDuration())
				if mode == "open-retry" {
					if !p.retryEnd.IsZero() || actual != "未知" {
						t.Fatal("缺失结束信号时实际退避应未知")
					}
				} else if actual == "未知" || p.retryEnd.After(p.first) {
					t.Fatalf("退避结束信号缺失或乱序 %+v", p)
				}
				retry = fmt.Sprintf("%s attempt=%d 计划=%dms 实测=%s", p.retry.Reason, p.retry.Attempt, p.retry.Planned, actual)
			} else if !p.retryStart.IsZero() || !p.retryEnd.IsZero() {
				t.Fatal("静默被推断为退避")
			} else if wait != total {
				t.Fatal("无退避信号时应保留全部就绪后等待")
			}
			t.Logf("准备=%v 适配器=%v 启动=%v 启动至就绪=%s 就绪至首输出=%s 退避=%s 等待执行器响应（原因未知）=%s 首输出距起点=%v",
				prepared.Sub(begin), p.launch.Sub(prepared), p.started.Sub(p.launch), ready, total, retry, wait, p.first.Sub(begin))
		})
	}
}
