package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	token := os.Getenv("DFS_INTERACTIVE_TOKEN")
	if token == "" {
		token = "default-token"
	}
	pid := os.Getpid()
	fmt.Printf("STARTUP_TOKEN=%s PID=%d\r\n", token, pid)
	fmt.Printf("STEP1_DONE\r\n")
	fmt.Printf("WAITING_FOR_HUMAN: type continue\r\n")

	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		fmt.Printf("ABORTED_EOF PID=%d\r\n", pid)
		os.Exit(2)
	}
	humanLine := strings.TrimSpace(sc.Text())
	if humanLine != "continue" {
		fmt.Printf("UNEXPECTED_HUMAN_INPUT PID=%d\r\n", pid)
		os.Exit(3)
	}
	fmt.Printf("HUMAN_ACK PID=%d\r\n", pid)
	fmt.Printf("STEP2_WAITING_AGENT\r\n")

	if !sc.Scan() {
		fmt.Printf("ABORTED_EOF_STEP2 PID=%d\r\n", pid)
		os.Exit(4)
	}
	agentLine := strings.TrimSpace(sc.Text())
	if agentLine != "agent-go" {
		fmt.Printf("UNEXPECTED_AGENT_INPUT=%s PID=%d\r\n", agentLine, pid)
		os.Exit(5)
	}
	fmt.Printf("RESUMED_OK PID=%d STARTUP_COUNT=1\r\n", pid)
}
