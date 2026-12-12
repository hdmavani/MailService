#!/bin/bash
# Generate a secure HMAC secret for domain configuration

echo "Generating HMAC secret..."
SECRET=$(openssl rand -hex 32)

echo ""
echo "====================================="
echo "Generated HMAC Secret:"
echo "====================================="
echo "$SECRET"
echo ""
echo "Copy this secret to your maild.yaml config:"
echo ""
echo "domains:"
echo "  yourdomain.com:"
echo "    hmac_secret: \"$SECRET\""
echo ""
echo "IMPORTANT: Also use this same secret in your Cloudflare Worker environment variable HMAC_KEY"
echo "====================================="
