#!/bin/bash

# Email System Configuration Validator
# Checks common configuration issues that cause email drops

echo "==================================="
echo "Email System Configuration Check"
echo "==================================="
echo ""

# Change to project directory
PROJECT_DIR="${PROJECT_DIR:-$(cd "$(dirname "$0")/.." && pwd)}"
cd "$PROJECT_DIR"
echo "✓ Changed to $PROJECT_DIR"

ISSUES_FOUND=0

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

function check_pass() {
    echo -e "${GREEN}✓${NC} $1"
}

function check_fail() {
    echo -e "${RED}✗${NC} $1"
    ISSUES_FOUND=$((ISSUES_FOUND + 1))
}

function check_warn() {
    echo -e "${YELLOW}⚠${NC} $1"
}

# Check 1: Cloudflare IP Ranges
echo "1. Checking Cloudflare IP Ranges Configuration"
echo "----------------------------------------------"

BACKEND_CONFIG="./backend/configs/maild.yaml"

if [ ! -f "$BACKEND_CONFIG" ]; then
    check_fail "Backend config not found at $BACKEND_CONFIG"
else
    check_pass "Backend config file exists"

    # Check if IP ranges are configured
    if grep -q "cloudflare_ip_ranges:" "$BACKEND_CONFIG"; then
        check_pass "Cloudflare IP ranges section found"

        # Count configured ranges
        RANGE_COUNT=$(grep -A 20 "cloudflare_ip_ranges:" "$BACKEND_CONFIG" | grep -c "^\s*-\s")
        if [ "$RANGE_COUNT" -lt 10 ]; then
            check_warn "Only $RANGE_COUNT IP ranges configured (should be ~14)"
            echo "   Update from: https://www.cloudflare.com/ips/"
        else
            check_pass "$RANGE_COUNT IP ranges configured"
        fi
    else
        check_fail "Cloudflare IP ranges not configured"
        echo "   Add to $BACKEND_CONFIG under security section"
    fi
fi

echo ""

# Check 2: Storage Configuration
echo "2. Checking Storage Configuration"
echo "----------------------------------"

if [ -f "$BACKEND_CONFIG" ]; then
    if grep -q "max_size_bytes:" "$BACKEND_CONFIG"; then
        MAX_SIZE=$(grep "max_size_bytes:" "$BACKEND_CONFIG" | awk '{print $2}')
        MAX_SIZE_MB=$((MAX_SIZE / 1024 / 1024))
        check_pass "Max email size: ${MAX_SIZE_MB}MB"

        if [ "$MAX_SIZE" -lt 10485760 ]; then  # 10MB
            check_warn "Max size is quite small, might reject legitimate emails"
        fi
    else
        check_fail "Max email size not configured"
    fi

    if grep -q "root_dir:" "$BACKEND_CONFIG"; then
        MAIL_DIR=$(grep "root_dir:" "$BACKEND_CONFIG" | awk '{print $2}')
        check_pass "Mailstore directory: $MAIL_DIR"

        # Check if directory exists and is writable
        if [ -d "$MAIL_DIR" ]; then
            if [ -w "$MAIL_DIR" ]; then
                check_pass "Mailstore directory is writable"
            else
                check_fail "Mailstore directory is NOT writable"
            fi

            # Check disk space
            AVAILABLE=$(df -h "$MAIL_DIR" | awk 'NR==2 {print $4}')
            check_pass "Available space: $AVAILABLE"
        else
            check_fail "Mailstore directory does not exist: $MAIL_DIR"
        fi
    fi
fi

echo ""

# Check 3: Worker Configuration
echo "3. Checking Cloudflare Worker"
echo "------------------------------"

WORKER_FILE="./worker/index.js"

if [ ! -f "$WORKER_FILE" ]; then
    check_fail "Worker file not found at $WORKER_FILE"
else
    check_pass "Worker file exists"

    # Check for error handling
    if grep -q "if (!response.ok)" "$WORKER_FILE"; then
        check_pass "Worker has response error handling"
    else
        check_fail "Worker lacks response error handling"
    fi

    # Check for logging
    if grep -q "console.error" "$WORKER_FILE"; then
        check_pass "Worker has error logging"
    else
        check_warn "Worker may lack comprehensive error logging"
    fi
fi

echo ""

# Check 4: Backend Service
echo "4. Checking Backend Service"
echo "----------------------------"

# Try to check if backend is running
BACKEND_PORT=$(grep "port:" "$BACKEND_CONFIG" 2>/dev/null | head -1 | awk '{print $2}')

if [ -z "$BACKEND_PORT" ]; then
    check_warn "Cannot determine backend port from config"
else
    check_pass "Backend configured on port $BACKEND_PORT"

    # Try to connect to backend
    if command -v nc &> /dev/null; then
        if nc -z localhost "$BACKEND_PORT" 2>/dev/null; then
            check_pass "Backend is listening on port $BACKEND_PORT"
        else
            check_fail "Backend is NOT listening on port $BACKEND_PORT"
        fi
    else
        check_warn "Cannot check if backend is running (nc not installed)"
    fi
fi

echo ""

# Check 5: Required Headers Setup
echo "5. Checking Required Headers"
echo "-----------------------------"

if [ -f "$WORKER_FILE" ]; then
    REQUIRED_HEADERS=("Content-Type" "X-Mail-Domain" "X-Mailbox" "X-Mail-Timestamp" "X-Mail-Signature")

    for header in "${REQUIRED_HEADERS[@]}"; do
        if grep -q "'$header':" "$WORKER_FILE" || grep -q "\"$header\":" "$WORKER_FILE"; then
            check_pass "Worker sets $header header"
        else
            check_fail "Worker may not set $header header"
        fi
    done
fi

echo ""

# Check 6: HMAC Configuration
echo "6. Checking HMAC Configuration"
echo "-------------------------------"

if [ -f "$WORKER_FILE" ]; then
    if grep -q "env.HMAC_KEY" "$WORKER_FILE"; then
        check_pass "Worker uses HMAC_KEY environment variable"
        echo "   ⚠  Remember to set this in Cloudflare Dashboard:"
        echo "      Workers & Pages → Settings → Variables → HMAC_KEY"
    else
        check_fail "Worker doesn't reference HMAC_KEY"
    fi
fi

echo ""

# Summary
echo "========================================="
echo "Summary"
echo "========================================="

if [ $ISSUES_FOUND -eq 0 ]; then
    echo -e "${GREEN}✓ No critical issues found!${NC}"
    echo ""
    echo "If you're still experiencing dropped emails:"
    echo "  1. Check Cloudflare Worker logs: npx wrangler tail"
    echo "  2. Check backend logs: tail -f /path/to/logs/maild.log"
    echo "  3. Run: ./scripts/check-email-drops.sh /path/to/logs/maild.log"
else
    echo -e "${RED}✗ Found $ISSUES_FOUND issue(s) that need attention${NC}"
    echo ""
    echo "Fix the issues above, then re-run this script."
fi

echo ""
echo "Next Steps:"
echo "-----------"
echo "1. Deploy updated worker: cd worker && npx wrangler publish"
echo "2. Restart backend: cd backend && ./bin/maild"
echo "3. Send test email: echo 'Test' | mail -s 'Test' test@yourdomain.com"
echo "4. Monitor logs: tail -f /path/to/logs/maild.log"
echo ""
