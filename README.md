# NotifySync

Lightweight, zero-dependency **Android → Linux** notification sync over your local Wi-Fi.

When your phone and laptop are on the same Wi-Fi, notifications appear on your laptop immediately. When either device is offline or on a different network, notifications accumulate in a persistent SQLite queue on the phone and flush automatically in order once both are back on the same Wi-Fi.

---

## Download (Prebuilt)

Every push to `main` / `master` automatically builds and publishes the latest binaries via GitHub Actions:

- **Android APK:** [notifysync-android.apk](https://github.com/Nithin0620/SyncMobileNotificationToLaptop/releases/latest/download/notifysync-android.apk)
- **Linux Binary (`amd64`):** [notifysync-linux-amd64](https://github.com/Nithin0620/SyncMobileNotificationToLaptop/releases/latest/download/notifysync-linux-amd64)

*(Or browse all builds on the [Releases](https://github.com/Nithin0620/SyncMobileNotificationToLaptop/releases) / [Actions](https://github.com/Nithin0620/SyncMobileNotificationToLaptop/actions) tab.)*

---

## Features

- **Zero third-party dependencies** — Pure Go stdlib on Linux; pure Kotlin + Android SDK (`SQLiteOpenHelper`, `NotificationListenerService`, `java.net.Socket`) on Android.
- **Store-and-forward offline queue** — Notifications are saved to `queue.db` on the phone and only deleted after the laptop sends an `{"ack":"<id>"}` confirmation.
- **Automatic LAN discovery** — Phone discovers the laptop's local IP via UDP broadcast (`:9877`), no static IP needed.
- **Token-authenticated** — First-run pairing token stored in `~/.config/notifysync/secret` (constant-time verified).
- **OTP Copy button** — Automatically detects 4–8 digit OTP/verification codes and adds a **Copy `<code>`** action button to the Linux popup notification (copies via `xclip`).
- **Direct SMS capture** — Includes `SmsReceiver` (`RECEIVE_SMS`) alongside `NotificationListenerService` so classic SMS OTPs are captured directly.
- **Direct Email OTP watcher (optional)** — Polls an IMAP inbox (`~/.config/notifysync/imap.json`) on the laptop and surfaces email OTPs with the **Copy `<code>`** button.
- **Per-app Blocklist** — Choose specific Android apps to exclude from syncing via the **Blocked Apps** checklist in the app.
- **Deduplication** — Laptop deduplicates by notification UUID in case an ACK is lost; phone filters ongoing/group-summary noise and rapid duplicate updates.

---

## Architecture

```text
[Android Phone]                                      [Linux Laptop]
  NotifListener / SmsReceiver                          notifysync (Go daemon)
        │                                                    ▲
        ▼                                                    │
  SQLite Queue (queue.db)                                    │
        │                                                    │
        ├── UDP Broadcast "NOTIFYSYNC?" (:9877) ────────────►│ Replies "NOTIFYSYNC 9876"
        │                                                    │
        └── TCP JSON-lines (:9876) ─────────────────────────►│──► notify-send (+ Copy OTP)
                ▲                                            │
                └────────────── {"ack":"<id>"} ◄─────────────┘
        │
  Delete from queue.db only after ACK
```

### Wire Protocol (Newline-delimited JSON over TCP `:9876`)
1. **Auth:** `{"token":"<pairing-secret>"}`
2. **Notification:** `{"id":"<uuid>","app":"Messages","title":"Alice","body":"Your OTP is 482910","ts":1700000000}`
3. **Ack:** `{"ack":"<uuid>"}`

---

## Project Structure

```text
notifysync/
├── laptop/                 # Go receiver daemon (Linux)
│   ├── go.mod
│   ├── main.go
│   ├── main_test.go
│   └── README.md
└── android/                # Native Kotlin app (Android)
    ├── build.gradle.kts
    ├── settings.gradle.kts
    └── app/src/main/
        ├── AndroidManifest.xml
        ├── res/layout/activity_main.xml
        └── java/com/notifysync/
            ├── MainActivity.kt
            ├── NotifListener.kt
            ├── SmsReceiver.kt
            ├── SyncService.kt
            ├── SyncClient.kt
            └── QueueDb.kt
```

---

## Setup

### 1. Laptop (Linux)

**Requirements:** Go 1.24+, `notify-send` (`libnotify-bin`), and `xclip` (for the Copy OTP button).

```bash
cd laptop
go test ./...
go build -o notifysync .
./notifysync
```

On first run, it generates and prints a pairing token saved at `~/.config/notifysync/secret`.

**Firewall (`ufw`):** Allow the TCP and UDP ports on your LAN:
```bash
sudo ufw allow 9876/tcp
sudo ufw allow 9877/udp
```

#### Optional: Auto-start with `systemd --user`
Create `~/.config/systemd/user/notifysync.service`:
```ini
[Unit]
Description=NotifySync Laptop Receiver
After=graphical-session.target

[Service]
ExecStart=/home/%u/Projects/notifysync/laptop/notifysync
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
```
Enable and start:
```bash
systemctl --user enable --now notifysync
```

#### Optional: Direct Email OTPs via IMAP
Create `~/.config/notifysync/imap.json` (e.g., using a Gmail App Password):
```json
{
  "host": "imap.gmail.com:993",
  "user": "you@gmail.com",
  "password": "your-16-char-app-password",
  "interval_sec": 15
}
```
Restart `notifysync`; new unread emails containing an OTP/verification code will trigger a desktop popup with the **Copy** button without marking emails as read.

---

### 2. Phone (Android)

Open `android/` in **Android Studio** and run on your phone, or build from the terminal:
```bash
cd android
./gradlew assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

In the **NotifySync** app:
1. Paste the pairing token printed by the laptop and tap **Save Token & Start**.
2. Tap **Grant Notification Access** and enable **NotifySync**.
3. Allow **SMS** permission when prompted.
   - *Sideloaded APK on Android 13+:* If SMS permission is restricted, open **Settings → Apps → NotifySync → ⋮ (top right) → Allow restricted settings**, then allow SMS.

---

## Troubleshooting

- **"Sensitive notification content hidden" on Android 15/16+ (OTPs / Telegram):**
  - **Option A:** Turn off **Settings → Notifications → Enhanced notifications** (or *Suggest actions and replies for notifications*).
  - **Option B (ADB):** With USB debugging enabled (and on Realme/ColorOS/Xiaomi, *Disable permission monitoring* ON in Developer Options):
    ```bash
    adb shell cmd appops set --user 0 com.notifysync RECEIVE_SENSITIVE_NOTIFICATIONS allow
    ```
- **Notifications not popping up as banners on Ubuntu GNOME:**
  - Make sure **Do Not Disturb** is OFF:
    ```bash
    gsettings set org.gnome.desktop.notifications show-banners true
    ```
- **Background killing on Xiaomi / Realme / Samsung:**
  - Exempt **NotifySync** from battery optimization in Android Settings.
