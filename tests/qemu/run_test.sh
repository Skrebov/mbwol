#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

# Configuration
SERVER_IP="${SERVER_IP:-}"
HTTP_PORT="${HTTP_PORT:-8000}"
WOL_PORT=9
MAC_ADDR="${MAC_ADDR:-52:54:00:12:34:56}"
HOST_ID="${HOST_ID:-node1}"
CONFIG_NAME="${CONFIG_NAME:-target-os}"
BOOT_ENTRY="${BOOT_ENTRY:-1}"
TIMEOUT="${TIMEOUT:-90}"
OVMF_PATH="${OVMF_PATH:-}"
MBWOL_BIN="${MBWOL_BIN:-}"

while [ $# -gt 0 ]; do
    case "$1" in
        --timeout)
            TIMEOUT="$2"
            shift 2
            ;;
        --boot-entry)
            BOOT_ENTRY="$2"
            shift 2
            ;;
        --server-ip)
            SERVER_IP="$2"
            shift 2
            ;;
        --help|-h)
            echo "Usage: $0 [options]"
            echo "Options:"
            echo "  --timeout <sec>      Timeout per boot in seconds (default: 90)"
            echo "  --boot-entry <entry> Expected boot entry number (default: 1)"
            echo "  --server-ip <ip>     Server IP address (default: auto-detected)"
            exit 0
            ;;
        *)
            echo "Unknown option: $1" >&2
            exit 1
            ;;
    esac
done

# Neither arm of the test should be able to pass as the other.
if [[ ! "$BOOT_ENTRY" =~ ^[1-9][0-9]*$ || ! "$TIMEOUT" =~ ^[1-9][0-9]*$ || ! "$CONFIG_NAME" =~ ^[a-zA-Z0-9_-]+$ || "$CONFIG_NAME" == "local-default" ]]; then
    echo "Expected positive boot entry and timeout, and a distinct OS name" >&2
    exit 1
fi

# Locate mbwol binary
if [ -n "$MBWOL_BIN" ] && [ -x "$MBWOL_BIN" ]; then
    :
elif [ -x "/usr/local/bin/mbwol" ]; then
    MBWOL_BIN="/usr/local/bin/mbwol"
elif [ -x "$REPO_ROOT/mbwol" ]; then
    MBWOL_BIN="$REPO_ROOT/mbwol"
elif which mbwol >/dev/null 2>&1; then
    MBWOL_BIN="$(which mbwol)"
else
    echo "Error: mbwol binary not found." >&2
    exit 1
fi

# Locate OVMF firmware
if [ -z "$OVMF_PATH" ]; then
    for candidate in \
        /usr/share/ovmf/OVMF.fd \
        /usr/share/OVMF/OVMF_CODE.fd \
        /usr/share/OVMF/OVMF.fd \
        /usr/share/edk2-ovmf/x64/OVMF.fd; do
        if [ -f "$candidate" ]; then
            OVMF_PATH="$candidate"
            break
        fi
    done
fi

if [ -z "$OVMF_PATH" ] || [ ! -f "$OVMF_PATH" ]; then
    echo "Error: OVMF firmware not found." >&2
    exit 1
fi

# Determine server IP
if [ -z "$SERVER_IP" ]; then
    SERVER_IP=$(ip -4 addr show eth0 2>/dev/null | awk '/inet / {print $2}' | cut -d/ -f1 || true)
    if [ -z "$SERVER_IP" ]; then
        SERVER_IP=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
    fi
    if [ -z "$SERVER_IP" ]; then
        SERVER_IP="127.0.0.1"
    fi
fi

TMP_DIR=$(mktemp -d /tmp/mbwol-qemu-test.XXXXXX)

MBWOL_PID=""
WOL_PID=""
QEMU_PID=""

cleanup() {
    local exit_code=$?
    if [ -n "$QEMU_PID" ] && kill -0 "$QEMU_PID" 2>/dev/null; then
        kill -9 "$QEMU_PID" 2>/dev/null || true
        wait "$QEMU_PID" 2>/dev/null || true
    fi
    if [ -n "$WOL_PID" ] && kill -0 "$WOL_PID" 2>/dev/null; then
        kill -9 "$WOL_PID" 2>/dev/null || true
        wait "$WOL_PID" 2>/dev/null || true
    fi
    if [ -n "$MBWOL_PID" ] && kill -0 "$MBWOL_PID" 2>/dev/null; then
        kill -9 "$MBWOL_PID" 2>/dev/null || true
        wait "$MBWOL_PID" 2>/dev/null || true
    fi
    rm -rf "$TMP_DIR"
    exit "$exit_code"
}
trap cleanup EXIT INT TERM

echo "Using server IP: $SERVER_IP"
echo "Using mbwol binary: $MBWOL_BIN"
echo "Using OVMF firmware: $OVMF_PATH"

# Write mbwol configuration
cat << EOF > "$TMP_DIR/mbwol.json"
{
  "hosts": {
    "$HOST_ID": {
      "id": "$HOST_ID",
      "ip": "$SERVER_IP",
      "macAddress": "$MAC_ADDR",
      "broadcastIp": "127.0.0.1",
      "configs": ["$CONFIG_NAME", "local-default"],
      "timeout": $TIMEOUT,
      "resetAfterGet": true
    }
  }
}
EOF

# Prepare GRUB configuration
sed -e "s/<server-ip>/$SERVER_IP/g" -e "s/<config-name>/$CONFIG_NAME/g" -e "s/<boot-entry>/$BOOT_ENTRY/g" "$SCRIPT_DIR/grub.cfg" > "$TMP_DIR/grub.cfg"

# Generate standalone GRUB EFI binary
grub-mkstandalone \
    -O x86_64-efi \
    -o "$TMP_DIR/bootx64.efi" \
    --modules="net efinet tftp cat serial" \
    "/boot/grub/grub.cfg=$TMP_DIR/grub.cfg"

# Create FAT EFI system partition image
dd if=/dev/zero of="$TMP_DIR/esp.img" bs=1M count=64 status=none
mkfs.vfat "$TMP_DIR/esp.img" >/dev/null
mmd -i "$TMP_DIR/esp.img" ::EFI
mmd -i "$TMP_DIR/esp.img" ::EFI/BOOT
mcopy -i "$TMP_DIR/esp.img" "$TMP_DIR/bootx64.efi" ::EFI/BOOT/BOOTX64.EFI

# Start mbwol server
MBWOL_CONFIG_FILE="$TMP_DIR/mbwol.json" \
MBWOL_HTTP_PORT="$HTTP_PORT" \
MBWOL_API_TOKEN=qemu-test MBWOL_VERBOSE=true \
"$MBWOL_BIN" > "$TMP_DIR/mbwol.log" 2>&1 &
MBWOL_PID=$!

# Wait for mbwol HTTP API
API_READY=false
for _ in $(seq 1 50); do
    if curl -fs -o /dev/null "http://127.0.0.1:$HTTP_PORT/healthz" 2>/dev/null; then
        API_READY=true
        break
    fi
    sleep 0.1
done

if [ "$API_READY" = false ]; then
    echo "Error: mbwol server failed to start." >&2
    cat "$TMP_DIR/mbwol.log" >&2
    exit 1
fi
echo "mbwol server started (PID $MBWOL_PID)"

# Start Wake-on-LAN listener
python3 -u -c '
import socket
import sys

mac_str = sys.argv[1]
port = int(sys.argv[2])
timeout = float(sys.argv[3])
ready_file = sys.argv[4]

mac = bytes.fromhex(mac_str.replace(":", ""))
expected_magic = b"\xff" * 6 + mac * 16

sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
sock.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
sock.bind(("127.0.0.1", port))
sock.settimeout(timeout)

with open(ready_file, "w") as f:
    f.write("READY\n")

try:
    data, addr = sock.recvfrom(1024)
    if data == expected_magic:
        print(f"WoL packet verified from {addr}")
        sys.exit(0)
    else:
        print(f"Invalid WoL packet received: {data.hex()}", file=sys.stderr)
        sys.exit(1)
except socket.timeout:
    print("Timed out waiting for WoL packet", file=sys.stderr)
    sys.exit(1)
' "$MAC_ADDR" "$WOL_PORT" "10.0" "$TMP_DIR/wol_ready" > "$TMP_DIR/wol.log" 2>&1 &
WOL_PID=$!

# Wait for WoL listener socket to bind
for _ in $(seq 1 50); do
    if [ -f "$TMP_DIR/wol_ready" ]; then
        break
    fi
    sleep 0.1
done

request_boot() {
    curl -fsS -X POST -H 'Authorization: Bearer qemu-test' \
        "http://127.0.0.1:$HTTP_PORT/boot/$HOST_ID/$1" || {
        cat "$TMP_DIR/mbwol.log" >&2
        exit 1
    }
}

request_boot "$CONFIG_NAME"
if ! wait "$WOL_PID"; then
    cat "$TMP_DIR/wol.log" >&2
    exit 1
fi
WOL_PID=""
echo "Wake-on-LAN magic packet captured and verified"

check_boot() {
    local scenario="$1" expected="$2" log="$TMP_DIR/$1.log" start=$SECONDS
    echo "Checking $scenario (expected entry $expected)"
    qemu-system-x86_64 \
        -display none -serial stdio -monitor none -no-reboot \
        -bios "$OVMF_PATH" \
        -drive file="$TMP_DIR/esp.img",format=raw,if=ide,snapshot=on \
        -netdev user,id=net0 \
        -device virtio-net-pci,netdev=net0 > "$log" 2>&1 &
    QEMU_PID=$!
    while kill -0 "$QEMU_PID" 2>/dev/null && (( SECONDS - start < TIMEOUT )); do
        if grep -Eq 'BOOT_ENTRY=[0-9]+[[:space:]]' "$log"; then break; fi
        sleep 0.2
    done
    kill "$QEMU_PID" 2>/dev/null || true
    wait "$QEMU_PID" 2>/dev/null || true
    QEMU_PID=""
    if ! grep -Eq "BOOT_ENTRY=$expected([^0-9]|$)" "$log"; then
        cat "$log" "$TMP_DIR/mbwol.log" >&2
        exit 1
    fi
    echo "Passed $scenario in $((SECONDS-start)) seconds"
}

check_boot override "$BOOT_ENTRY"
# Prove the transfer consumed the selection, independent of the GRUB fallback.
curl -fsS -H 'Authorization: Bearer qemu-test' "http://127.0.0.1:$HTTP_PORT/boot/$HOST_ID" |
    python3 -c 'import json,sys; sys.exit(json.load(sys.stdin)["pending"] is not None)'
check_boot after-reset 0
request_boot "$CONFIG_NAME"
request_boot local-default
check_boot superseded 0
kill "$MBWOL_PID"
wait "$MBWOL_PID" || true
MBWOL_PID=""
check_boot offline 0
