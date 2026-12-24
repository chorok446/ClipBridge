package core

import (
	"strings"
	"testing"
	"time"
)

func TestAutoIsOptInAndStops(t *testing.T) {
	h, addr := testHub(t)
	remote := connect(t, h, addr)
	events := make(chan Event, 12)
	d := &Desktop{dir: t.TempDir(), hub: h, config: prefs{Mode: "hub"}, emit: func(e Event) { events <- e }}
	d.handle(Command{Op: "put", Auto: true, Text: "old"})
	if h.handle(Request{Op: "get"}, true).Text != "" {
		t.Fatal("unexpected startup upload")
	}
	remote.send(t, Request{Op: "put", Text: "before opt-in"})
	d.handle(Command{Op: "auto", Auto: true})
	wait := func(match func(Event) bool) {
		t.Helper()
		timeout := time.After(2 * time.Second)
		for {
			select {
			case e := <-events:
				if match(e) {
					return
				}
				if e.Kind == "autoClip" {
					t.Fatal("unexpected incoming clip")
				}
			case <-timeout:
				t.Fatal("desktop did not receive event")
			}
		}
	}
	wait(func(e Event) bool { return e.Kind == "link" && e.Value == "connected" })
	remote.send(t, Request{Op: "put", Text: "new"})
	wait(func(e Event) bool { return e.Kind == "autoClip" && e.Value == "new" })
	d.handle(Command{Op: "auto", Auto: false})
	remote.send(t, Request{Op: "put", Text: "after pause"})
	d.handle(Command{Op: "put", Text: "manual"})
	if remote.send(t, Request{Op: "get"}).Text != "manual" {
		t.Fatal("manual send")
	}
	d.handle(Command{Op: "get"})
	wait(func(e Event) bool { return e.Kind == "clip" && e.Value == "manual" })
}

func TestBoundary(t *testing.T) {
	h, addr := testHub(t)
	client := connect(t, h, addr)
	text := strings.Repeat("<", MaxText)
	client.send(t, Request{Op: "put", Text: text})
	if got := client.send(t, Request{Op: "get"}); got.Text != text {
		t.Fatal("64KiB round trip")
	}
	if _, _, err := exchange(addr, client.Pin, Request{Op: "put", Token: client.Token, Text: text + "!"}); err == nil {
		t.Fatal("oversize accepted")
	}
}

func TestSharingPersistenceAcrossRestart(t *testing.T) {
	h, addr := testHub(t)
	sender := connect(t, h, addr)
	dir := t.TempDir()
	d1 := &Desktop{dir: dir, hub: h, config: prefs{Mode: "hub"}, emit: func(Event) {}}
	if err := save(dir+"/desktop.json", d1.config); err != nil {
		t.Fatal(err)
	}
	d1.handle(Command{Op: "auto", Auto: true, Sharing: 2})
	d1.generation.Add(1)

	events2 := make(chan Event, 16)
	d2 := &Desktop{dir: dir, hub: h, emit: func(e Event) { events2 <- e }}
	defer d2.generation.Add(1)
	d2.handle(Command{Op: "init"})

	gotMode := false
	gotConnected := false
	timeout := time.After(2 * time.Second)
	for !(gotMode && gotConnected) {
		select {
		case e := <-events2:
			if e.Kind == "mode" && e.Sharing == 2 {
				gotMode = true
			}
			if e.Kind == "link" && e.Value == "connected" {
				gotConnected = true
			}
		case <-timeout:
			t.Fatalf("did not restore sharing=2 and auto-connect (mode=%v, connected=%v)", gotMode, gotConnected)
		}
	}
	sender.send(t, Request{Op: "put", Text: "persisted auto sync"})
	for {
		select {
		case e := <-events2:
			if e.Kind == "autoClip" {
				if e.Value != "persisted auto sync" {
					t.Fatalf("unexpected autoClip value: %+v", e)
				}
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("did not auto-receive after restart")
		}
	}
}

func TestSendOnlyKeepsHistoryLiveWithoutReceiving(t *testing.T) {
	h, addr := testHub(t)
	phone := connect(t, h, addr)
	phone.send(t, Request{Op: "devices", Device: "Galaxy S25"})
	events := make(chan Event, 64)
	d := &Desktop{dir: t.TempDir(), hub: h, config: prefs{Mode: "hub"}, emit: func(e Event) { events <- e }}
	next := func(kind string) Event {
		t.Helper()
		timeout := time.After(2 * time.Second)
		for {
			select {
			case e := <-events:
				if e.Kind == "autoClip" && kind != "autoClip" {
					t.Fatal("applied a clip while receiving is off")
				}
				if e.Kind == kind {
					return e
				}
			case <-timeout:
				t.Fatalf("no %s event", kind)
			}
		}
	}
	d.handle(Command{Op: "auto", Sharing: shareSend})
	if next("link").Value != "connected" || !d.auto {
		t.Fatal("send-only mode must stay connected and allow automatic sending")
	}
	next("history")
	phone.send(t, Request{Op: "put", Text: "from phone"})
	if list := next("history").History; len(list) != 1 || list[0].From != "Galaxy S25" {
		t.Fatalf("history source: %+v", list)
	}
	d.handle(Command{Op: "auto", Sharing: shareBoth})
	next("link")
	phone.send(t, Request{Op: "put", Text: "again"})
	if e := next("autoClip"); e.Value != "again" || e.From != "Galaxy S25" {
		t.Fatalf("clip source: %+v", e)
	}
	if own := phone.send(t, Request{Op: "history"}).History[0]; own.From != "" {
		t.Fatalf("own item must not name a source: %+v", own)
	}
}
