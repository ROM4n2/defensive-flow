package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// 只实现本地实验的单次请求。probe.retry 是夹具私有事件。
func main() {
	input, err := io.ReadAll(os.Stdin)
	if err != nil || string(input) != "读取 hello.txt" {
		os.Exit(1)
	}
	data, err := os.ReadFile("hello.txt")
	if err != nil {
		os.Exit(1)
	}
	mode := os.Args[1]
	if mode != "no-ready" {
		fmt.Println(`{"type":"turn.started"}`)
	}
	if mode == "retry" || mode == "open-retry" {
		fmt.Println(`{"type":"probe.retry","reason":"busy","attempt":2,"planned_ms":20}`)
		time.Sleep(30 * time.Millisecond)
		if mode == "retry" {
			fmt.Println(`{"type":"probe.resumed"}`)
		}
	}
	time.Sleep(10 * time.Millisecond)
	fmt.Printf(`{"type":"item.completed","item":{"type":"agent_message","text":%q}}`+"\n", strings.TrimSpace(string(data)))
}
