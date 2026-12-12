#!/bin/bash

# Cloudflare Worker Log Analysis Script
# This script helps you quickly check for email drops in Cloudflare Worker logs

echo "==================================="
echo "Cloudflare Worker Email Drop Check"
echo "==================================="
echo ""
echo "This script helps you analyze Cloudflare Worker logs for dropped emails."
echo ""
echo "IMPORTANT: You need to view Cloudflare Worker logs via:"
echo "  1. Cloudflare Dashboard → Workers & Pages → [Your Worker] → Logs"
echo "  2. Use 'wrangler tail' command (if you have wrangler CLI installed)"
echo ""
echo "-----------------------------------"
echo "Wrangler CLI Method:"
echo "-----------------------------------"
echo ""
echo "If you have wrangler installed, run:"
echo "  npx wrangler tail --format=pretty"
echo ""
echo "Or install wrangler:"
echo "  npm install -g wrangler"
echo "  wrangler login"
echo "  wrangler tail"
echo ""
echo "-----------------------------------"
echo "What to Look For in Worker Logs:"
echo "-----------------------------------"
echo ""
echo "✅ SUCCESS: Look for 'Email forwarded successfully'"
echo "   - Contains: mailbox, domain, id, size, from"
echo ""
echo "❌ BACKEND REJECTION: Look for 'Backend rejected email'"
echo "   - Shows HTTP status code (403, 400, 413, 500)"
echo "   - Shows error message from backend"
echo "   - Contains: status, errorBody, mailbox, domain"
echo ""
echo "❌ WORKER ERROR: Look for 'Failed to forward email'"
echo "   - Shows exception/error details"
echo "   - Contains: error message, stack trace"
echo ""
echo "-----------------------------------"
echo "Common Error Patterns:"
echo "-----------------------------------"
echo ""
echo "Status 403 + 'Invalid signature' → HMAC mismatch"
echo "Status 403 + 'IP validation' → Not from Cloudflare IP"
echo "Status 403 + 'Domain not configured' → Domain missing in backend"
echo "Status 400 + 'Missing required headers' → Worker config issue"
echo "Status 413 + 'Email too large' → Exceeds size limit"
echo "Status 500 → Backend storage/database error"
echo ""
echo "-----------------------------------"
echo "Check Backend Logs:"
echo "-----------------------------------"
echo ""

# Check if backend log path is provided
if [ -z "$1" ]; then
    echo "Usage: $0 <path-to-backend-logs>"
    echo ""
    echo "Example:"
    echo "  $0 /var/log/maild/maild.log"
    echo ""
    echo "Or to follow logs in real-time:"
    echo "  tail -f /var/log/maild/maild.log | grep -E 'rejected:|failed to|error'"
    exit 0
fi

LOG_FILE="$1"

if [ ! -f "$LOG_FILE" ]; then
    echo "❌ Log file not found: $LOG_FILE"
    exit 1
fi

echo "Analyzing backend log: $LOG_FILE"
echo ""

echo "📊 Rejection Summary (Last 100 lines):"
echo "--------------------------------------"
tail -100 "$LOG_FILE" | grep -c "rejected:" | xargs -I {} echo "Total rejections: {}"

echo ""
echo "📋 Rejection Breakdown:"
echo "----------------------"
echo -n "  Invalid content-type: "
tail -100 "$LOG_FILE" | grep -c "rejected: invalid content-type"

echo -n "  Missing headers: "
tail -100 "$LOG_FILE" | grep -c "rejected: missing headers"

echo -n "  Unknown domain: "
tail -100 "$LOG_FILE" | grep -c "rejected: unknown domain"

echo -n "  HMAC failures: "
tail -100 "$LOG_FILE" | grep -c "rejected: HMAC verification failed"

echo -n "  Email too large: "
tail -100 "$LOG_FILE" | grep -c "rejected: email too large"

echo -n "  IP validation: "
tail -100 "$LOG_FILE" | grep -c "Forbidden: Request not from Cloudflare IP"

echo ""
echo "⚠️  Storage/Database Errors:"
echo "----------------------------"
echo -n "  Failed to store email: "
tail -100 "$LOG_FILE" | grep -c "failed to store email"

echo -n "  Failed to insert metadata: "
tail -100 "$LOG_FILE" | grep -c "failed to insert email metadata"

echo ""
echo "📈 Recent Rejection Details:"
echo "---------------------------"
tail -50 "$LOG_FILE" | grep -E "rejected:|failed to" | tail -10

echo ""
echo "✅ To monitor in real-time, run:"
echo "   tail -f $LOG_FILE | grep --line-buffered -E 'rejected:|failed to|error|audit'"
