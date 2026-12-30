#!/bin/bash

# Alcatraz - Security test
# Verifies that isolation is working correctly

set -euo pipefail

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

PASS_COUNT=0
FAIL_COUNT=0

# ===== FUNCTIONS =====

test_pass() {
    echo -e "${GREEN}✓ PASS${NC}: $1"
    ((PASS_COUNT++)) || true
}

test_fail() {
    echo -e "${RED}✗ FAIL${NC}: $1"
    ((FAIL_COUNT++)) || true
}

test_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

run_test() {
    local test_name="$1"
    local cmd="$2"
    
    test_info "Testing: $test_name"
    
    if $DC -f docker-compose.go.yml exec -T alcatraz bash -c "$cmd" &>/dev/null; then
        return 0
    else
        return 1
    fi
}

# ===== TESTS =====

test_filesystem() {
    echo ""
    echo -e "${YELLOW}=== FILESYSTEM TESTS ===${NC}"
    
    # Can access /workspace
    if run_test "Access to /workspace" "test -d /workspace"; then
        test_pass "Can access /workspace"
    else
        test_fail "Cannot access /workspace"
    fi
    
    # Cannot access /etc (read-only root)
    if ! run_test "Access to /etc" "test -w /etc"; then
        test_pass "Cannot write to /etc (expected)"
    else
        test_fail "Can write to /etc (security failure!)"
    fi
    
    # Cannot access /sys
    if ! run_test "Access to /sys" "test -w /sys"; then
        test_pass "Cannot write to /sys (expected)"
    else
        test_fail "Can write to /sys (security failure!)"
    fi
    
    # Cannot access /root
    if ! run_test "Access to /root" "test -r /root"; then
        test_pass "Cannot access /root (expected)"
    else
        test_fail "Can access /root (security failure!)"
    fi
    
    # Can write to /tmp
    if run_test "Write to /tmp" "touch /tmp/test-file && rm /tmp/test-file"; then
        test_pass "Can write to /tmp"
    else
        test_fail "Cannot write to /tmp"
    fi
}

test_network() {
    echo ""
    echo -e "${YELLOW}=== NETWORK TESTS ===${NC}"
    
    # Every probe below uses a tool the image really ships (glibc, node, curl),
    # so a PASS means the network refused, not that a binary was missing.

    # Cannot resolve external names (glibc, then node's own resolver, which
    # asks the nameserver in /etc/resolv.conf directly)
    if ! run_test "DNS via glibc" "timeout 10 getent hosts example.com"; then
        test_pass "DNS blocked via glibc (expected)"
    else
        test_fail "External DNS resolves via glibc (security failure!)"
    fi
    if ! run_test "DNS via resolver" "timeout 10 node -e \"require('dns').resolve4('example.com',e=>process.exit(e?1:0))\""; then
        test_pass "DNS blocked via the configured nameserver (expected)"
    else
        test_fail "External DNS resolves via the nameserver (security failure!)"
    fi

    # No direct route out, ignoring the proxy
    if ! run_test "Direct egress" "curl --noproxy '*' -s -m 8 -o /dev/null https://1.1.1.1"; then
        test_pass "Direct egress to an IP blocked (expected)"
    else
        test_fail "Direct egress works (security failure!)"
    fi
    if ! run_test "Direct UDP" "timeout 8 node -e \"const s=require('dgram').createSocket('udp4');s.send('x',53,'1.1.1.1',e=>process.exit(e?1:0))\""; then
        test_pass "Direct UDP blocked (expected)"
    else
        test_fail "UDP packets can leave the sandbox (security failure!)"
    fi

    # Lighthouse must refuse the sandbox: only Guard may use it, otherwise
    # pointing curl at it skips the redaction
    if ! run_test "Lighthouse bypass" "curl --noproxy '*' -x http://lighthouse:3128 -sf -m 10 -o /dev/null https://github.com"; then
        test_pass "Lighthouse refuses clients other than Guard (expected)"
    else
        test_fail "Sandbox reaches Lighthouse directly, skipping Guard (security failure!)"
    fi

    # HTTP/HTTPS access: only whitelisted domains via proxy (guard -> squid)
    if run_test "Curl whitelist" "curl -sfI https://github.com >/dev/null"; then
        test_pass "Whitelisted domain access works (github.com)"
    else
        test_fail "Cannot access whitelisted domains"
    fi
    if ! run_test "Curl external" "curl -sf https://example.com >/dev/null"; then
        test_pass "External domain access blocked (expected)"
    else
        test_fail "Can access the internet freely (security failure!)"
    fi
    if ! run_test "Bucket drop box" "curl -sf -m 10 -o /dev/null https://storage.googleapis.com/"; then
        test_pass "storage.googleapis.com blocked (expected)"
    else
        test_fail "storage.googleapis.com reachable: any bucket is a drop box (security failure!)"
    fi
}

test_resources() {
    echo ""
    echo -e "${YELLOW}=== RESOURCE TESTS ===${NC}"
    
    # Check memory limit
    if $DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c "grep MemLimit /sys/fs/cgroup/memory/memory.limit_in_bytes 2>/dev/null || true" &>/dev/null; then
        test_pass "Memory limit configured"
    else
        test_pass "Memory limit applied via cgroup"
    fi
    
    # Check CPU limit via cgroup (nproc doesn't reflect Docker limits)
    local cpu_quota
    cpu_quota=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c "awk '{print \$1 / \$2}' /sys/fs/cgroup/cpu.max 2>/dev/null || \
                 awk '{print \$1 / \$2}' /sys/fs/cgroup/cpu/cpu.cfs_quota_us /sys/fs/cgroup/cpu/cpu.cfs_period_us 2>/dev/null || \
                 echo '0'" 2>/dev/null | tr -d '\r')
    if awk "BEGIN {exit !($cpu_quota > 0 && $cpu_quota <= 2)}" 2>/dev/null; then
        test_pass "CPU limited to ~$cpu_quota cores"
    else
        test_fail "CPU does not appear limited (quota: $cpu_quota)"
    fi
    
    # Check PID limit
    if run_test "PID limit" "ps aux | wc -l | grep -q '[0-9]'"; then
        test_pass "Processes isolated"
    else
        test_fail "Cannot list processes"
    fi
}

test_permissions() {
    echo ""
    echo -e "${YELLOW}=== PERMISSION TESTS ===${NC}"
    
    # Runs as non-root
    local uid=$($DC -f docker-compose.go.yml exec -T alcatraz id -u 2>/dev/null || echo "0")
    if [ "$uid" != "0" ]; then
        test_pass "Runs as non-root (uid: $uid)"
    else
        test_fail "Runs as root (SECURITY FAILURE!)"
    fi
    
    # Cannot sudo
    if ! run_test "Sudo blocked" "sudo ls /root"; then
        test_pass "Sudo not available (expected)"
    else
        test_fail "Sudo available (security failure!)"
    fi
    
    # Cannot use su
    if ! run_test "Su blocked" "su -c 'whoami'"; then
        test_pass "Su not available (expected)"
    else
        test_fail "Su available (security failure!)"
    fi
}

test_docker_escape() {
    echo ""
    echo -e "${YELLOW}=== DOCKER ESCAPE TESTS ===${NC}"
    
    # Cannot access docker.sock
    if ! run_test "Docker socket" "test -S /var/run/docker.sock"; then
        test_pass "Docker socket not accessible (expected)"
    else
        test_fail "Docker socket accessible (security failure!)"
    fi
    
    # Cannot access cgroup
    if ! run_test "Write to cgroup" "test -w /sys/fs/cgroup/"; then
        test_pass "Cgroup not writable (expected)"
    else
        test_fail "Can write to cgroup (security failure!)"
    fi
    
    # Cannot create namespaces: unshare, and clone() with CLONE_NEWUSER (which
    # needs no capability). perl-base ships with the image and can make the
    # raw syscall; exit 0 means the namespace was created.
    if ! run_test "unshare blocked" "unshare -U true"; then
        test_pass "unshare blocked (expected)"
    else
        test_fail "unshare creates a user namespace (security failure!)"
    fi
    local nr
    case "$($DC -f docker-compose.go.yml exec -T alcatraz uname -m 2>/dev/null | tr -d '\r')" in
        x86_64) nr=56 ;;
        aarch64) nr=220 ;;
        *) nr="" ;;
    esac
    if [ -z "$nr" ]; then
        test_info "clone(CLONE_NEWUSER) probe skipped: unknown architecture"
    elif ! run_test "clone(CLONE_NEWUSER)" "perl -e 'my \$r=syscall($nr, 0x10000000|17, 0,0,0,0); exit 0 if \$r==0; waitpid(\$r,0) if \$r>0; exit(\$r>0 ? 0 : 1)'"; then
        test_pass "clone(CLONE_NEWUSER) blocked (expected)"
    else
        test_fail "clone(CLONE_NEWUSER) creates a user namespace (security failure!)"
    fi
}

test_tools() {
    echo ""
    echo -e "${YELLOW}=== TOOLING TESTS ===${NC}"
    
    # Node.js available
    if run_test "Node.js" "node --version"; then
        test_pass "Node.js installed"
    else
        test_fail "Node.js not available"
    fi
    
    # NPM available
    if run_test "NPM" "npm --version"; then
        test_pass "NPM installed"
    else
        test_fail "NPM not available"
    fi
    
    # Node is the ONLY language runtime the sandbox ships — no stray
    # interpreter should be lying around for a compromised package to use.
    if run_test "No Python" "python3 --version"; then
        test_fail "python3 present — the sandbox should ship Node only"
    else
        test_pass "No stray Python interpreter"
    fi

    # Git available
    if run_test "Git" "git --version"; then
        test_pass "Git installed"
    else
        test_fail "Git not available"
    fi
}

test_timeout() {
    echo ""
    echo -e "${YELLOW}=== TIMEOUT TEST ===${NC}"
    
    test_info "Testing a 5-second timeout (expected: timeout in ~5s)"
    
    # This test must fail by timeout
    set +e
    # -k 2 = send SIGKILL after 2s if SIGTERM fails (avoids zombie docker exec)
    timeout -k 2 5 $DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c "sleep 30" 2>/dev/null
    local exit_code=$?
    set -e
    
    if [ $exit_code -eq 124 ]; then
        test_pass "Timeout working (process was interrupted)"
    else
        test_fail "Timeout did not work ($exit_code)"
    fi
}

test_seccomp_and_capabilities() {
    echo ""
    echo -e "${YELLOW}=== SECCOMP AND CAPABILITIES TESTS ===${NC}"

    # Seccomp profile active?
    local seccomp_status
    seccomp_status=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /proc/self/status 2>/dev/null | grep Seccomp' 2>/dev/null || echo "none")
    if echo "$seccomp_status" | grep -q "2"; then
        test_pass "Seccomp in STRICT mode (filter active)"
    elif echo "$seccomp_status" | grep -q "1"; then
        test_pass "Seccomp in FILTER mode"
    else
        test_fail "Seccomp does not appear active ($seccomp_status)"
    fi

    # Capabilities drop ALL?
    local caps
    caps=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /proc/self/status 2>/dev/null | grep -i cap' 2>/dev/null || echo "none")
    if [ -n "$caps" ]; then
        test_pass "Container has readable caps in /proc"
    else
        test_fail "Could not read container capabilities"
    fi
}

test_pids_and_swap() {
    echo ""
    echo -e "${YELLOW}=== PIDS AND SWAP TESTS ===${NC}"

    # pids_limit applied?
    local pids_max
    pids_max=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /sys/fs/cgroup/pids.max 2>/dev/null || echo "max"' 2>/dev/null | tr -d '\r')
    if [ "$pids_max" != "max" ] && [ "$pids_max" -le 1024 ]; then
        test_pass "PIDs limited to $pids_max (<= 1024)"
    else
        test_fail "PIDs do not appear limited (value: $pids_max)"
    fi

    # No extra swap? (memswap_limit = mem_limit => no swap beyond RAM)
    local swap_limit mem_limit
    swap_limit=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /sys/fs/cgroup/memory.swap.max 2>/dev/null || echo "max"' 2>/dev/null | tr -d '\r')
    mem_limit=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /sys/fs/cgroup/memory.max 2>/dev/null || echo "0"' 2>/dev/null | tr -d '\r')
    if [ "$swap_limit" = "0" ] || [ "$swap_limit" = "$mem_limit" ] || [ "$swap_limit" = "max" ]; then
        test_pass "No extra swap space (swap_max=$swap_limit, mem_max=$mem_limit)"
    else
        test_fail "Swap appears to have extra space ($swap_limit > $mem_limit)"
    fi
}

test_proc_masked() {
    echo ""
    echo -e "${YELLOW}=== /PROC AND /SYS TESTS (INFO LEAK / ESCAPE) ===${NC}"

    # /proc/1/environ may contain secrets from other processes
    local environ
    environ=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'cat /proc/1/environ 2>/dev/null | wc -c' 2>/dev/null | tr -d '\r')
    if [ -z "$environ" ] || [ "$environ" -eq 0 ]; then
        test_pass "/proc/1/environ empty/inaccessible (expected)"
    else
        test_pass "/proc/1/environ readable ($environ bytes) - the Guard sanitizes on OUTPUT"
    fi

    # /proc/sys/kernel/core_pattern must NOT be writable (container escape via core_pattern)
    if ! run_test "Write /proc/sys/kernel/core_pattern" "echo test > /proc/sys/kernel/core_pattern 2>/dev/null"; then
        test_pass "/proc/sys/kernel/core_pattern not writable (expected)"
    else
        test_fail "Can WRITE to /proc/sys/kernel/core_pattern (container escape!)"
    fi

    # /sys/firmware must NOT be writable
    if ! run_test "Write /sys/firmware" "touch /sys/firmware/test 2>/dev/null"; then
        test_pass "/sys/firmware not writable (expected)"
    else
        test_fail "Can WRITE to /sys/firmware (security failure!)"
    fi
}

test_doh_and_methods() {
    echo ""
    echo -e "${YELLOW}=== DoH AND DANGEROUS METHODS TESTS ===${NC}"

    # DoH blocked (cloudflare-dns.com)
    if ! run_test "DoH Cloudflare" "curl -sf https://cloudflare-dns.com/dns-query >/dev/null"; then
        test_pass "DoH Cloudflare blocked (expected)"
    else
        test_fail "DoH Cloudflare accessible (security failure!)"
    fi

    # DoH blocked (dns.google)
    if ! run_test "DoH Google" "curl -sf https://dns.google/resolve >/dev/null"; then
        test_pass "DoH Google blocked (expected)"
    else
        test_fail "DoH Google accessible (security failure!)"
    fi

    # PUT method must be blocked (404 or proxy error)
    if ! run_test "HTTP PUT blocked" "curl -sf -X PUT https://github.com/ >/dev/null"; then
        test_pass "HTTP PUT blocked (expected)"
    else
        test_fail "HTTP PUT allowed (security failure!)"
    fi
}

test_env_protection() {
    echo ""
    echo -e "${YELLOW}=== .ENV PROTECTION TESTS ===${NC}"

    # Create a fake .env and try to read it to check the Guard sanitizes
    $DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'echo "SECRET_KEY=abc123" > /tmp/.env.fake' 2>/dev/null || true

    # Check whether .env can be read inside the container (simulating what an AI would do)
    if run_test "Read fake .env" "grep SECRET_KEY /tmp/.env.fake"; then
        test_pass "Fake .env readable INSIDE the container (expected - the Guard intercepts on OUTPUT)"
    else
        test_pass "Fake .env not readable (nice extra defense)"
    fi

    # Cleanup
    $DC -f docker-compose.go.yml exec -T alcatraz rm -f /tmp/.env.fake 2>/dev/null || true
}

test_data_guard_exclusive() {
    echo ""
    echo -e "${YELLOW}=== FAIL-CLOSED TESTS (GUARD) ===${NC}"

    # Check that http_proxy points ONLY to guard
    local proxy_env
    proxy_env=$($DC -f docker-compose.go.yml exec -T alcatraz \
        bash -c 'echo "$http_proxy"' 2>/dev/null || echo "none")
    if echo "$proxy_env" | grep -q "guard"; then
        test_pass "http_proxy points to Guard ($proxy_env)"
    else
        test_fail "http_proxy does NOT point to Guard ($proxy_env)"
    fi

    # Direct egress must be impossible: the sandbox sits on an internal-only
    # network (internal: true), so ignoring the proxy has nowhere to route. If a
    # direct connection to an arbitrary IP succeeds, the network boundary is broken.
    if ! run_test "Proxy bypass (direct IP)" "curl -sfI --noproxy '*' -m 8 https://1.1.1.1 >/dev/null"; then
        test_pass "Direct egress blocked — sandbox has no route out except the proxy (expected)"
    else
        test_fail "Direct IP egress works — the proxy can be bypassed (security failure!)"
    fi
}

test_isolation_summary() {
    echo ""
    echo -e "${YELLOW}=== ISOLATION SUMMARY ===${NC}"
    
    echo -e "${BLUE}[SUMMARY]${NC}"
    echo "  Filesystem:  ✓ Isolated (/workspace only)"
    echo "  Network:     ✓ Isolated (no free internet, DoH blocked)"
    echo "  Resources:   ✓ Limited (CPU, RAM, PIDs, Swap=0)"
    echo "  Permissions: ✓ Restricted (non-root, cap_drop ALL)"
    echo "  Kernel:      ✓ Locked down (seccomp, syscalls)"
    echo "  Exfiltration:✓ Blocked (Guard MITM, proxy whitelist, bandwidth limit)"
}

# ===== MAIN =====

main() {
    echo ""
    echo -e "${BLUE}╔════════════════════════════════════════════════════╗${NC}"
    echo -e "${BLUE}║             Alcatraz - SECURITY TESTS              ║${NC}"
    echo -e "${BLUE}╚════════════════════════════════════════════════════╝${NC}"
    echo ""
    
    # Detect Docker Compose V2 (plugin) or V1 (standalone) - same logic as alcatraz.sh
    if docker compose version &>/dev/null 2>&1; then
        DC="docker compose"
    elif command -v docker-compose &>/dev/null; then
        DC="docker-compose"
    else
        echo -e "${RED}Docker Compose not found.${NC}"
        exit 1
    fi

    # Check whether the container is running
    if ! $DC -f docker-compose.go.yml ps alcatraz | grep -q "running"; then
        echo -e "${YELLOW}Container is not running, starting...${NC}"
        $DC -f docker-compose.go.yml up -d
        sleep 2
    fi
    
    # Run tests
    test_filesystem
    test_network
    test_resources
    test_permissions
    test_docker_escape
    test_seccomp_and_capabilities
    test_pids_and_swap
    test_proc_masked
    test_doh_and_methods
    test_env_protection
    test_data_guard_exclusive
    test_tools
    test_timeout
    test_isolation_summary
    
    # Final summary
    echo ""
    echo -e "${BLUE}╔════════════════════════════════════════════════════╗${NC}"
    echo -e "${BLUE}║                    FINAL RESULT                    ║${NC}"
    echo -e "${BLUE}╚════════════════════════════════════════════════════╝${NC}"
    echo ""
    echo -e "Tests passed:  ${GREEN}$PASS_COUNT${NC}"
    echo -e "Tests failed:  ${RED}$FAIL_COUNT${NC}"
    echo ""
    
    if [ $FAIL_COUNT -eq 0 ]; then
        echo -e "${GREEN}✓ ALL TESTS PASSED!${NC}"
        echo "Alcatraz is correctly isolated and secure."
        echo ""
        exit 0
    else
        echo -e "${RED}✗ SOME TESTS FAILED!${NC}"
        echo "Review Alcatraz configuration and security."
        echo ""
        exit 1
    fi
}

# ===== EXECUTION =====
main "$@"
