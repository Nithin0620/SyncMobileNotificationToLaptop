package main

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

type authMsg struct {
	Token string `json:"token"`
}

type notifMsg struct {
	ID    string `json:"id"`
	App   string `json:"app"`
	Title string `json:"title"`
	Body  string `json:"body"`
	TS    int64  `json:"ts"`
}

type ackMsg struct {
	Ack string `json:"ack"`
}

type dedupCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func newDedupCache() *dedupCache {
	return &dedupCache{seen: make(map[string]time.Time)}
}

func (c *dedupCache) addIfNew(id string) bool {
	if id == "" {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if _, ok := c.seen[id]; ok {
		return false
	}
	// prune old entries if cache grows
	if len(c.seen) > 1000 {
		cutoff := now.Add(-24 * time.Hour)
		for k, t := range c.seen {
			if t.Before(cutoff) {
				delete(c.seen, k)
			}
		}
	}
	c.seen[id] = now
	return true
}

func main() {
	port := flag.Int("port", 9876, "TCP port to listen on")
	discoverPort := flag.Int("discover-port", 9877, "UDP port for LAN discovery")
	secretFlag := flag.String("secret", "", "shared secret token (auto-generated if empty)")
	showQR := flag.Bool("qr", false, "print pairing QR code and exit")
	flag.Parse()

	secret, err := loadOrCreateSecret(*secretFlag)
	if err != nil {
		log.Fatalf("secret error: %v", err)
	}

	if *showQR {
		qr, err := qrcode.New("notifysync://"+secret, qrcode.Medium)
		if err != nil {
			log.Fatalf("qr error: %v", err)
		}
		fmt.Println(qr.ToSmallString(false))
		fmt.Printf("Token: %s\n", secret)
		return
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatalf("tcp listen: %v", err)
	}
	defer ln.Close()

	udpConn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", *discoverPort))
	if err != nil {
		log.Fatalf("udp listen: %v", err)
	}
	defer udpConn.Close()

	log.Printf("notifysync listening on tcp :%d (udp discovery :%d)", *port, *discoverPort)
	log.Printf("pairing token: %s", secret)

	cache := newDedupCache()
	notifyFn := sendDesktopNotification

	go runDiscovery(udpConn, *port)
	startIMAPWatcher(cache, notifyFn)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				log.Printf("accept error: %v", err)
				continue
			}
			go handleConn(conn, secret, cache, notifyFn)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Println("shutting down")
}

func runDiscovery(pc net.PacketConn, tcpPort int) {
	buf := make([]byte, 256)
	reply := []byte(fmt.Sprintf("NOTIFYSYNC %d", tcpPort))
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		if strings.TrimSpace(string(buf[:n])) == "NOTIFYSYNC?" {
			_, _ = pc.WriteTo(reply, addr)
		}
	}
}

func handleConn(conn net.Conn, secret string, cache *dedupCache, notify func(notifMsg) error) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 512*1024)

	if !scanner.Scan() {
		return
	}
	var auth authMsg
	if err := json.Unmarshal(scanner.Bytes(), &auth); err != nil {
		return
	}
	if subtle.ConstantTimeCompare([]byte(auth.Token), []byte(secret)) != 1 {
		log.Printf("rejected %s: bad token", conn.RemoteAddr())
		return
	}

	// clear short auth deadline; keep idle timeout reasonable
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
		if !scanner.Scan() {
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line == `{"ping":true}` {
			continue
		}

		var n notifMsg
		if err := json.Unmarshal([]byte(line), &n); err != nil {
			log.Printf("bad payload from %s: %v", conn.RemoteAddr(), err)
			continue
		}

		if cache.addIfNew(n.ID) {
			if err := notify(n); err != nil {
				log.Printf("notify failed: %v", err)
				continue
			}
		}

		if n.ID != "" {
			ack, _ := json.Marshal(ackMsg{Ack: n.ID})
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := conn.Write(append(ack, '\n')); err != nil {
				return
			}
		}
	}
}

var (
	otpKeywordRe = regexp.MustCompile(`(?i)\b(otp|code|pin|passcode|verif\w*|2fa|one[- ]time|login)\b`)
	otpDigitsRe  = regexp.MustCompile(`(?:^|[^0-9+\-])(\d{4,8})(?:$|[^0-9\-])`)
)

func extractOTP(text string) string {
	if !otpKeywordRe.MatchString(text) {
		return ""
	}
	m := otpDigitsRe.FindStringSubmatch(text)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func sendDesktopNotification(n notifMsg) error {
	app := n.App
	if app == "" {
		app = "Phone"
	}
	title := n.Title
	if title == "" {
		title = app
	}

	otp := extractOTP(title + " " + n.Body)
	if otp == "" {
		return exec.Command("notify-send", "-a", app, title, n.Body).Run()
	}

	cmd := exec.Command("notify-send", "-a", app, "-A", "copy=Copy "+otp, title, n.Body)
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return err
	}

	// Wait in background so TCP ACK isn't blocked until the banner is clicked/dismissed
	go func() {
		if err := cmd.Wait(); err == nil && strings.TrimSpace(out.String()) == "copy" {
			cp := exec.Command("xclip", "-selection", "clipboard")
			cp.Stdin = strings.NewReader(otp)
			if err := cp.Run(); err != nil {
				log.Printf("clipboard copy failed: %v", err)
			}
		}
	}()
	return nil
}

func loadOrCreateSecret(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if env := os.Getenv("NOTIFYSYNC_SECRET"); env != "" {
		return env, nil
	}

	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(cfgDir, "notifysync", "secret")
	if data, err := os.ReadFile(path); err == nil {
		if s := strings.TrimSpace(string(data)); s != "" {
			return s, nil
		}
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(b)

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(secret+"\n"), 0600); err != nil {
		return "", err
	}
	return secret, nil
}
