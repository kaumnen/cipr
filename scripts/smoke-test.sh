#!/usr/bin/env bash

set -euo pipefail

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
WORK_DIR=$(mktemp -d)
trap 'rm -rf "$WORK_DIR"' EXIT

BIN="$WORK_DIR/cipr"

(
    cd "$ROOT_DIR"
    go build -o "$BIN" .
)

export HOME="$WORK_DIR/home"
export XDG_CACHE_HOME="$WORK_DIR/cache"
mkdir -p "$HOME" "$XDG_CACHE_HOME"

run_and_expect() {
    local name=$1
    local expected=$2
    shift 2

    local output="$WORK_DIR/${name}.out"
    "$BIN" "$@" >"$output"
    if ! grep -Fq -- "$expected" "$output"; then
        echo "Smoke test '$name' did not contain expected output: $expected" >&2
        return 1
    fi
}

run_and_expect help 'default "config"' --help
run_and_expect version 'cipr version ' --version
run_and_expect atlassian "44.220.40.160/28" atlassian \
    --source "$ROOT_DIR/internal/testdata/atlassian_sample.json" --ipv4 \
    --filter-product jira --filter-direction egress \
    --filter-region us-east-1 --filter-perimeter fedramp-moderate
test "$(wc -l < "$WORK_DIR/atlassian.out")" -eq 1
run_and_expect aws "44.192.140.112/28" aws \
    --source "$ROOT_DIR/internal/testdata/mock_ip_ranges_response.json" \
    --ipv4 --filter-region us-east-1 --filter-service EBS \
    --filter-network-border-group us-east-1
run_and_expect azure "13.66.143.220/30" azure \
    --source "$ROOT_DIR/internal/testdata/azure_servicetags_sample.json" --ipv4
run_and_expect gcp "34.80.0.0/15" gcp \
    --source "$ROOT_DIR/internal/testdata/gcp_cloud_sample.json" --ipv4 \
    --filter-scope asia-east1 --filter-service "Google Cloud"
test "$(wc -l < "$WORK_DIR/gcp.out")" -eq 1
run_and_expect cloudflare-v4 "173.245.48.0/20" cloudflare \
    --source "$ROOT_DIR/internal/testdata/cloudflare_ipv4.txt" --ipv4
run_and_expect cloudflare-v6 "2400:cb00::/32" cloudflare \
    --source "$ROOT_DIR/internal/testdata/cloudflare_ipv6.txt" --ipv6
run_and_expect digitalocean "5.101.96.0/21" do \
    --source "$ROOT_DIR/internal/testdata/do.csv" --ipv4 \
    --filter-country NL --filter-city Amsterdam
run_and_expect fastly-v4 "151.101.0.0/16" fastly \
    --source "$ROOT_DIR/internal/testdata/fastly_sample.json" --ipv4
test "$(wc -l < "$WORK_DIR/fastly-v4.out")" -eq 21
run_and_expect fastly-v6 "2a04:4e40::/32" fastly \
    --source "$ROOT_DIR/internal/testdata/fastly_sample.json" --ipv6
test "$(wc -l < "$WORK_DIR/fastly-v6.out")" -eq 3
run_and_expect github "192.30.252.0/22" github \
    --source "$ROOT_DIR/internal/testdata/github_meta_sample.json" --ipv4 \
    --filter-service web
run_and_expect googlebot-v4 "192.178.4.0/27" googlebot \
    --source "$ROOT_DIR/internal/testdata/googlebot_sample.json" --ipv4
test "$(wc -l < "$WORK_DIR/googlebot-v4.out")" -eq 10
run_and_expect googlebot-v6 "2001:4860:4801:10::/64" googlebot \
    --source "$ROOT_DIR/internal/testdata/googlebot_sample.json" --ipv6
test "$(wc -l < "$WORK_DIR/googlebot-v6.out")" -eq 5
run_and_expect icloud "172.224.224.0/27" icloud \
    --source "$ROOT_DIR/internal/testdata/icloud.csv" --ipv4 \
    --filter-country GB --filter-city London

while read -r provider fixture count; do
    run_and_expect "merge-$provider" "/" "$provider" --merge \
        --source "$ROOT_DIR/internal/testdata/$fixture"
    test "$(wc -l < "$WORK_DIR/merge-$provider.out")" -eq "$count"
done <<EOF_MERGE
atlassian atlassian_sample.json 6
aws aws.json 2838
do do.csv 218
github github_meta_sample.json 14
googlebot googlebot_sample.json 5
icloud icloud.csv 13316
EOF_MERGE
# These fixtures have nothing to merge, so check the merge ran.
while read -r provider fixture; do
    "$BIN" "$provider" --merge --debug --source "$ROOT_DIR/internal/testdata/$fixture" \
        >/dev/null 2>"$WORK_DIR/merge-$provider.err"
    grep -Fq '[debug] merge: ' "$WORK_DIR/merge-$provider.err"
done <<EOF_MERGE
azure azure_servicetags_sample.json
cloudflare cloudflare_ipv4.txt
fastly fastly_sample.json
gcp gcp_cloud_sample.json
EOF_MERGE
if "$BIN" aws --merge -v --source "$ROOT_DIR/internal/testdata/aws.json" >/dev/null 2>&1; then
    echo "Smoke test 'merge-verbose' should have failed" >&2
    exit 1
fi

CONFIGURE_HOME="$WORK_DIR/configure-home"
mkdir -p "$CONFIGURE_HOME"
HOME="$CONFIGURE_HOME" "$BIN" configure aws \
    --local-file "$ROOT_DIR/internal/testdata/aws.json" \
    --cache-ttl 0s \
    --proxy http://proxy.example:8080 \
    --debug >"$WORK_DIR/configure.out" 2>"$WORK_DIR/configure.err"
grep -Fq 'aws_active_source = "local-file"' "$WORK_DIR/configure.out"
grep -Fq 'proxy = "http://proxy.example:8080"' "$WORK_DIR/configure.out"
grep -Fq '[debug] config: using' "$WORK_DIR/configure.err"
grep -Fq "aws_local_file = '$ROOT_DIR/internal/testdata/aws.json'" \
    "$CONFIGURE_HOME/.config/cipr/cipr.toml"
grep -Fq "aws_cache_ttl = '0s'" "$CONFIGURE_HOME/.config/cipr/cipr.toml"

HOME="$CONFIGURE_HOME" "$BIN" configure aws --local-file= >"$WORK_DIR/configure-clear.out"
grep -Fq 'aws_active_source = "endpoint"' "$WORK_DIR/configure-clear.out"

CUSTOM_CONFIG="$WORK_DIR/custom-config/cipr.toml"
HOME="$CONFIGURE_HOME" "$BIN" --config "$CUSTOM_CONFIG" configure github \
    --cache-ttl 0s >"$WORK_DIR/configure-custom.out"
test -f "$CUSTOM_CONFIG"
grep -Fq "github_cache_ttl = '0s'" "$CUSTOM_CONFIG"

UNINSTALL_HOME="$WORK_DIR/uninstall-home"
mkdir -p "$UNINSTALL_HOME/.cipr/bin" "$UNINSTALL_HOME/.config/cipr" "$UNINSTALL_HOME/.cache/cipr"
cp "$BIN" "$UNINSTALL_HOME/.cipr/bin/cipr"
touch "$UNINSTALL_HOME/.config/cipr/cipr.toml"
touch "$UNINSTALL_HOME/.cache/cipr/ranges.cache"
HOME="$UNINSTALL_HOME" "$ROOT_DIR/uninstall.sh" >"$WORK_DIR/uninstall.out"

test ! -e "$UNINSTALL_HOME/.cipr/bin/cipr"
test ! -e "$UNINSTALL_HOME/.config/cipr"
test -e "$UNINSTALL_HOME/.cache/cipr/ranges.cache"

CONFIG_ONLY_HOME="$WORK_DIR/config-only-home"
mkdir -p "$CONFIG_ONLY_HOME/.config/cipr"
touch "$CONFIG_ONLY_HOME/.config/cipr/cipr.toml"
HOME="$CONFIG_ONLY_HOME" "$ROOT_DIR/uninstall.sh" >"$WORK_DIR/uninstall-config-only.out"
test ! -e "$CONFIG_ONLY_HOME/.config/cipr"

echo "Smoke tests passed."
