# notifysync (Laptop Receiver)

Minimal Go daemon that listens for phone notifications over LAN and displays them using `notify-send`.

## Run

```bash
cd ~/Projects/notifysync/laptop
go run .
```

On first run it generates a pairing token in `~/.config/notifysync/secret` and prints it.
You can also pass `-secret mytoken` or `-port 9876`.

## Build & Install

```bash
go build -o notifysync .
```

## Quick Local Test

In another terminal (replace `<token>` with the printed token):

```bash
printf '{"token":"<token>"}\n{"id":"1","app":"WhatsApp","title":"Test","body":"Hello from phone"}\n' | nc localhost 9876
```
