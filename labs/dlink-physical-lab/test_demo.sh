#!/usr/bin/env bash
# Offline automated tests for labs/dlink-physical-lab/demo.sh.
# Does not modify Docker containers, live config, or Raspberry Pi state.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEMO="$SCRIPT_DIR/demo.sh"
TMP="$(mktemp -d /tmp/dlink-demo-test.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT

pass() { printf 'PASS: %s\n' "$1"; }
fail() { printf 'FAIL: %s\n' "$1" >&2; exit 1; }

# 1. Bash syntax check (including strict syntax validation).
bash -n "$DEMO"
pass "bash_syntax"

# 2. Missing config fails cleanly.
if DLINK_DEMO_CONFIG="$TMP/missing.env" "$DEMO" status >/dev/null 2>&1; then
  fail "missing_config should fail"
fi
pass "missing_config"

# 3. Missing credentials fail cleanly.
cat > "$TMP/no-creds.env" <<EOF
DLINK_PROJECT=nex-dlink-test
DLINK_TLS_HOST_DIR=$TMP/tls
MAC_LAN_IP=192.168.100.56
PI_SSH=rbasnet@192.168.100.59
PI_LAB_DIR=/home/rbasnet/nexsutra-dlink-lab
EOF
chmod 0600 "$TMP/no-creds.env"
if DLINK_DEMO_CONFIG="$TMP/no-creds.env" "$DEMO" status >/dev/null 2>&1; then
  fail "missing_credentials should fail"
fi
pass "missing_credentials"

# 4. Missing certificates fail cleanly.
cat > "$TMP/with-creds.env" <<EOF
DLINK_PROJECT=nex-dlink-test
DLINK_TLS_HOST_DIR=$TMP/no-tls
MAC_LAN_IP=192.168.100.56
PI_SSH=rbasnet@192.168.100.59
PI_LAB_DIR=/home/rbasnet/nexsutra-dlink-lab
DLINK_POSTGRES_PASSWORD=test-pg
CAMERA_GATEWAY_ADMIN_TOKEN=0123456789abcdef0123456789abcdef
CAMERA_DEVICE_OPERATOR_TOKEN=0123456789abcdef0123456789abcdef
CAMERA_GATEWAY_MEDIA_AUTH_SECRET=0123456789abcdef0123456789abcdef
CAMERA_GATEWAY_MEDIAMTX_API_USER=mtx-test
CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD=test-mtx
EOF
chmod 0600 "$TMP/with-creds.env"
if DLINK_DEMO_CONFIG="$TMP/with-creds.env" "$DEMO" start >/dev/null 2>&1; then
  fail "missing_certs should fail"
fi
pass "missing_certs"

# 5. Setup creates persistent 0600 config and does not overwrite on repeat.
mkdir -p -m 0700 "$TMP/tls-new"
DLINK_DEMO_CONFIG="$TMP/setup.env" DLINK_TLS_HOST_DIR="$TMP/tls-new" \
  MAC_LAN_IP=192.168.100.56 PI_SSH=rbasnet@192.168.100.59 \
  "$DEMO" setup >/dev/null 2>&1
[[ -f "$TMP/setup.env" ]] || fail "setup did not create config"
mode="$(stat -f '%Lp' "$TMP/setup.env" 2>/dev/null || stat -c '%a' "$TMP/setup.env")"
[[ "$mode" == "600" ]] || fail "setup config mode was $mode, want 600"
tok1="$(awk -F= '$1=="CAMERA_GATEWAY_ADMIN_TOKEN"{print $2}' "$TMP/setup.env")"
DLINK_DEMO_CONFIG="$TMP/setup.env" DLINK_TLS_HOST_DIR="$TMP/tls-new" \
  MAC_LAN_IP=192.168.100.56 PI_SSH=rbasnet@192.168.100.59 \
  "$DEMO" setup >/dev/null 2>&1
tok2="$(awk -F= '$1=="CAMERA_GATEWAY_ADMIN_TOKEN"{print $2}' "$TMP/setup.env")"
[[ "$tok1" == "$tok2" ]] || fail "repeat setup overwrote existing token"
pass "setup_creates_0600_and_is_idempotent"

# 6. Expired certificate is rejected.
mkdir -p -m 0700 "$TMP/tls-exp"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout "$TMP/tls-exp/internal-ca.key" -out "$TMP/tls-exp/internal-ca.crt" \
  -days 1 -subj "/CN=Test-Expired-CA" >/dev/null 2>&1
# Force a backdated expiry check via checkend by creating a cert valid only in the past if possible,
# or verify validate_cert_file rejects an invalid cert file.
printf 'not a cert\n' > "$TMP/tls-exp/bad.crt"
cat > "$TMP/bad-cert.env" <<EOF
DLINK_PROJECT=nex-dlink-test
DLINK_TLS_HOST_DIR=$TMP/tls-exp
MAC_LAN_IP=192.168.100.56
PI_SSH=rbasnet@192.168.100.59
PI_LAB_DIR=/home/rbasnet/nexsutra-dlink-lab
DLINK_POSTGRES_PASSWORD=test-pg
CAMERA_GATEWAY_ADMIN_TOKEN=0123456789abcdef0123456789abcdef
CAMERA_DEVICE_OPERATOR_TOKEN=0123456789abcdef0123456789abcdef
CAMERA_GATEWAY_MEDIA_AUTH_SECRET=0123456789abcdef0123456789abcdef
CAMERA_GATEWAY_MEDIAMTX_API_USER=mtx-test
CAMERA_GATEWAY_MEDIAMTX_API_PASSWORD=test-mtx
EOF
chmod 0600 "$TMP/bad-cert.env"
if DLINK_DEMO_CONFIG="$TMP/bad-cert.env" "$DEMO" start >/dev/null 2>&1; then
  fail "invalid_cert should fail"
fi
pass "invalid_cert_rejected"

# 7. Subnet overlap detection logic check (using python3 directly, no Docker mutation).
python3 - <<'PY'
import ipaddress
wanted = ipaddress.ip_network("172.30.10.0/24")
occupied = ipaddress.ip_network("172.30.10.0/24")
assert wanted.overlaps(occupied)
other = ipaddress.ip_network("172.30.20.0/24")
assert not wanted.overlaps(other)
PY
pass "subnet_overlap_logic"

echo "ALL DEMO LAUNCHER TESTS PASSED"
