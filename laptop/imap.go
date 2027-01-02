package main

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type imapConfig struct {
	Host        string `json:"host"`
	User        string `json:"user"`
	Password    string `json:"password"`
	IntervalSec int    `json:"interval_sec"`
}

func loadIMAPConfig() (*imapConfig, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(cfgDir, "notifysync", "imap.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cfg imapConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Host == "" || cfg.User == "" || cfg.Password == "" {
		return nil, nil
	}
	if !strings.Contains(cfg.Host, ":") {
		cfg.Host += ":993"
	}
	if cfg.IntervalSec <= 0 {
		cfg.IntervalSec = 15
	}
	return &cfg, nil
}

func startIMAPWatcher(cache *dedupCache, notify func(notifMsg) error) {
	cfg, err := loadIMAPConfig()
	if err != nil {
		log.Printf("imap config error: %v", err)
		return
	}
	if cfg == nil {
		return
	}

	log.Printf("imap watcher enabled for %s (%s, every %ds)", cfg.User, cfg.Host, cfg.IntervalSec)
	go func() {
		initialized := false
		seenUIDs := make(map[string]bool)

		for {
			uids, err := fetchNewIMAPOTPs(cfg, &initialized, seenUIDs, cache, notify)
			if err != nil {
				log.Printf("imap poll error: %v", err)
			}
			_ = uids
			time.Sleep(time.Duration(cfg.IntervalSec) * time.Second)
		}
	}()
}

func fetchNewIMAPOTPs(
	cfg *imapConfig,
	initialized *bool,
	seenUIDs map[string]bool,
	cache *dedupCache,
	notify func(notifMsg) error,
) (int, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", cfg.Host, &tls.Config{MinVersion: tls.VersionTLS12})
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))

	r := bufio.NewReader(conn)
	// read server greeting
	if _, err := r.ReadString('\n'); err != nil {
		return 0, err
	}

	if _, err := imapCmd(conn, r, "A1", fmt.Sprintf(`LOGIN %q %q`, cfg.User, cfg.Password)); err != nil {
		return 0, err
	}
	if _, err := imapCmd(conn, r, "A2", "EXAMINE INBOX"); err != nil {
		return 0, err
	}

	lines, err := imapCmd(conn, r, "A3", "UID SEARCH UNSEEN")
	if err != nil {
		return 0, err
	}
	uids := parseIMAPSearchUIDs(lines)

	if !*initialized {
		for _, u := range uids {
			seenUIDs[u] = true
		}
		*initialized = true
		_, _ = imapCmd(conn, r, "A4", "LOGOUT")
		return 0, nil
	}

	sent := 0
	for _, u := range uids {
		if seenUIDs[u] {
			continue
		}
		seenUIDs[u] = true

		fetchLines, err := imapCmd(conn, r, "F"+u, fmt.Sprintf("UID FETCH %s (BODY.PEEK[HEADER.FIELDS (FROM SUBJECT)] BODY.PEEK[TEXT]<0.1024>)", u))
		if err != nil {
			continue
		}
		subject, body := parseIMAPFetch(fetchLines)
		if extractOTP(subject+" "+body) == "" {
			continue
		}
		id := "imap-" + u
		if cache.addIfNew(id) {
			if err := notify(notifMsg{
				ID:    id,
				App:   "Email",
				Title: subject,
				Body:  body,
				TS:    time.Now().UnixMilli(),
			}); err == nil {
				sent++
			}
		}
	}

	_, _ = imapCmd(conn, r, "A9", "LOGOUT")
	return sent, nil
}

func imapCmd(conn net.Conn, r *bufio.Reader, tag, cmd string) ([]string, error) {
	if _, err := fmt.Fprintf(conn, "%s %s\r\n", tag, cmd); err != nil {
		return nil, err
	}
	var lines []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, tag+" ") {
			if !strings.HasPrefix(line, tag+" OK") {
				return lines, fmt.Errorf("imap %s failed: %s", tag, line)
			}
			return lines, nil
		}
		lines = append(lines, line)
	}
}

func parseIMAPSearchUIDs(lines []string) []string {
	var uids []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "* SEARCH") {
			continue
		}
		for _, tok := range strings.Fields(strings.TrimPrefix(line, "* SEARCH")) {
			if _, err := strconv.Atoi(tok); err == nil {
				uids = append(uids, tok)
			}
		}
	}
	return uids
}

func parseIMAPFetch(lines []string) (subject string, body string) {
	var bodyLines []string
	inBody := false
	for _, line := range lines {
		if strings.HasPrefix(line, "Subject:") || strings.HasPrefix(line, "subject:") {
			subject = strings.TrimSpace(line[len("Subject:"):])
			continue
		}
		if strings.Contains(line, "BODY[TEXT]") {
			inBody = true
			continue
		}
		if inBody {
			if line == ")" || strings.HasPrefix(line, "* ") {
				inBody = false
				continue
			}
			if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "--") {
				bodyLines = append(bodyLines, trimmed)
			}
		}
	}
	if subject == "" {
		subject = "New Email OTP"
	}
	body = strings.Join(bodyLines, " ")
	if len(body) > 220 {
		body = body[:220] + "..."
	}
	return subject, body
}
