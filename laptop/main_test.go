package main

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestHandleConnAuthAndAck(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	var received []notifMsg
	cache := newDedupCache()
	done := make(chan struct{})

	go func() {
		defer close(done)
		handleConn(server, "topsecret", cache, func(n notifMsg) error {
			received = append(received, n)
			return nil
		})
	}()

	r := bufio.NewReader(client)

	// Authenticate + send one notification twice (simulate lost ACK retry)
	payload := strings.Join([]string{
		`{"token":"topsecret"}`,
		`{"id":"n1","app":"Messages","title":"Alice","body":"Hey!","ts":1700000000}`,
		`{"id":"n1","app":"Messages","title":"Alice","body":"Hey!","ts":1700000000}`,
	}, "\n") + "\n"

	if _, err := client.Write([]byte(payload)); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	for i := 0; i < 2; i++ {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read ack %d failed: %v", i, err)
		}
		var ack ackMsg
		if err := json.Unmarshal([]byte(line), &ack); err != nil || ack.Ack != "n1" {
			t.Fatalf("unexpected ack: %q", line)
		}
	}

	client.Close()
	<-done

	if len(received) != 1 {
		t.Fatalf("expected 1 notification after dedup, got %d", len(received))
	}
	if received[0].Title != "Alice" || received[0].Body != "Hey!" {
		t.Fatalf("unexpected notification content: %+v", received[0])
	}
}

func TestHandleConnRejectsBadToken(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()

	called := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleConn(server, "topsecret", newDedupCache(), func(n notifMsg) error {
			called = true
			return nil
		})
	}()

	_, _ = client.Write([]byte("{\"token\":\"wrong\"}\n{\"id\":\"n2\",\"title\":\"Hi\"}\n"))
	<-done

	if called {
		t.Fatal("notification should not be delivered with invalid token")
	}
}

func TestExtractOTP(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"Your OTP is 482910 for login", "482910"},
		{"Telegram code: 59301. Do not share.", "59301"},
		{"Use verification PIN 1234 to continue", "1234"},
		{"Meeting scheduled for 2026", ""},
		{"Call +919876543210 for support", ""},
	}
	for _, tc := range cases {
		if got := extractOTP(tc.text); got != tc.want {
			t.Fatalf("extractOTP(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestIMAPHelpers(t *testing.T) {
	uids := parseIMAPSearchUIDs([]string{"* SEARCH 101 105 109"})
	if len(uids) != 3 || uids[0] != "101" || uids[2] != "109" {
		t.Fatalf("unexpected uids: %v", uids)
	}

	subj, body := parseIMAPFetch([]string{
		"* 1 FETCH (UID 109 BODY[HEADER.FIELDS (FROM SUBJECT)] {42}",
		"Subject: Your login OTP",
		"From: noreply@example.com",
		"",
		"BODY[TEXT]<0> {28}",
		"Your OTP code is 849201.",
		")",
	})
	if subj != "Your login OTP" {
		t.Fatalf("unexpected subject: %q", subj)
	}
	if got := extractOTP(subj + " " + body); got != "849201" {
		t.Fatalf("expected OTP 849201, got %q (body=%q)", got, body)
	}
}
