package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
)

func TestListenLocal(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	address := occupied.Addr().String()

	listener, err := listenLocal(address, "")
	if err != nil {
		t.Fatalf("expected a fallback listener: %v", err)
	}
	defer listener.Close()
	if fallback := listener.Addr().(*net.TCPAddr); !fallback.IP.IsLoopback() || fallback.Port == occupied.Addr().(*net.TCPAddr).Port {
		t.Fatalf("unexpected fallback address: %s", fallback)
	}

	for _, override := range []string{address, "0.0.0.0:0"} {
		if listener, err := listenLocal(address, override); err == nil {
			listener.Close()
			t.Errorf("expected override %s to fail", override)
		}
	}
}

func TestRunMCPDemoCLI(t *testing.T) {
	origIn, origOut := os.Stdin, os.Stdout
	defer func() {
		os.Stdin, os.Stdout = origIn, origOut
	}()

	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = inR
	os.Stdout = outW

	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"Webhook","scope":"all"}}}`,
	}, "\n") + "\n"
	go func() {
		_, _ = inW.WriteString(requests)
		_ = inW.Close()
	}()

	var output bytes.Buffer
	copied := make(chan error, 1)
	go func() {
		_, err := output.ReadFrom(outR)
		copied <- err
	}()

	if err := runMCP([]string{"--demo"}); err != nil {
		t.Fatalf("runMCP failed: %v", err)
	}
	_ = outW.Close()
	if err := <-copied; err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON-RPC responses, got %d: %s", len(lines), output.String())
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &resp); err != nil {
		t.Fatalf("invalid JSON line %q: %v", lines[1], err)
	}
	rawRes, _ := json.Marshal(resp["result"])
	if !strings.Contains(string(rawRes), "Webhook") {
		t.Fatalf("expected Webhook memory hit in CLI output, got %s", rawRes)
	}
}
