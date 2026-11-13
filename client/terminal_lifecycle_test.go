package main

import (
	"sync"
	"testing"
	"time"
)

func TestTerminalCloseUnblocksAndRejectsAckWait(t *testing.T) {
	for _, closeFirst := range []bool{false, true} {
		term := &Terminal{cond: sync.NewCond(&sync.Mutex{}), ack_block: 1}
		if closeFirst {
			term.Close()
		}
		done := make(chan struct{})
		go func() { term.WaitAck(8192); close(done) }()
		term.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("ack wait survived terminal close")
		}
		term.Ack(100)
		if term.wait_ack.Load() != 0 {
			t.Fatal("closed terminal accumulated ack state")
		}
	}
}
