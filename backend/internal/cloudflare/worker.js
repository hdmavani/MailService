// One Worker serves every domain: each domain's signing secret is its own
// binding, HMAC_KEY_<DOMAIN> with "-" as "__" and "." as "_"
// (mail.example-co.com -> HMAC_KEY_MAIL_EXAMPLE__CO_COM). HMAC_KEY is the
// single secret of an older one-domain Worker.
function secretName(domain) {
  return 'HMAC_KEY_' + domain.toUpperCase().replace(/-/g, '__').replace(/\./g, '_');
}

// How long to wait for MailService before treating it as down
const INBOUND_TIMEOUT_MS = 25000;

export default {
  async email(message, env, ctx) {
    const timestamp = Math.floor(Date.now() / 1000);
    const mailbox = message.to;
    const domain = message.to.split('@')[1].toLowerCase();

    try {
      await deliver(message, env, timestamp, mailbox, domain);
    } catch (error) {
      console.error('Failed to forward email to backend', {
        error: error.message,
        mailbox: mailbox,
        domain: domain,
        timestamp: timestamp
      });

      // Keep the message when MailService can't take it: FALLBACK_ADDRESS
      // (a verified Email Routing destination) gets it as is, to import
      // later. Without one, fail so Cloudflare retries and then bounces.
      if (env.FALLBACK_ADDRESS) {
        await message.forward(env.FALLBACK_ADDRESS, new Headers({
          'X-MailService-Fallback': String(error.message).replace(/[\r\n]+/g, ' ').trim().slice(0, 200)
        }));
        console.log('Email sent to fallback address', { mailbox: mailbox, domain: domain });
        return;
      }
      throw error;
    }
  }
};

// deliver signs the message and posts it to MailService; it throws when
// MailService doesn't answer 2xx
async function deliver(message, env, timestamp, mailbox, domain) {
    // message.raw is a ReadableStream, convert to Uint8Array
    const reader = message.raw.getReader();
    const chunks = [];
    let totalLength = 0;

    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      chunks.push(value);
      totalLength += value.length;
    }

    // Combine all chunks into a single Uint8Array
    const emailBody = new Uint8Array(totalLength);
    let offset = 0;
    for (const chunk of chunks) {
      emailBody.set(chunk, offset);
      offset += chunk.length;
    }

    // Build HMAC message: timestamp + '\n' + emailBody
    const timestampBytes = new TextEncoder().encode(timestamp + '\n');
    const hmacMessage = new Uint8Array(timestampBytes.length + emailBody.length);
    hmacMessage.set(timestampBytes, 0);
    hmacMessage.set(emailBody, timestampBytes.length);

    // This domain's secret; refuse mail for a domain the Worker has none for
    const secret = env[secretName(domain)] ?? env.HMAC_KEY;
    if (!secret) {
      throw new Error(`No signing secret for ${domain}: connect it in MailService`);
    }

    // Import HMAC secret as CryptoKey (treat as UTF-8 string, same as backend)
    const keyData = new TextEncoder().encode(secret);
    const cryptoKey = await crypto.subtle.importKey(
      'raw',
      keyData,
      { name: 'HMAC', hash: 'SHA-256' },
      false,
      ['sign']
    );

    // Compute HMAC-SHA256 signature
    const sig = await crypto.subtle.sign(
      'HMAC',
      cryptoKey,
      hmacMessage
    );

    // Convert signature to hex (matching backend's hex encoding)
    const sigHex = Array.from(new Uint8Array(sig))
      .map(b => b.toString(16).padStart(2, '0'))
      .join('');

    // Forward to backend API with comprehensive error handling
    const response = await fetch(env.INBOUND_API, {
      method: 'POST',
      headers: {
        'Content-Type': 'message/rfc822',
        'X-Mail-Domain': domain,
        'X-Mailbox': mailbox,
        'X-Mail-Timestamp': timestamp.toString(),
        'X-Mail-Signature': sigHex
      },
      body: emailBody,
      signal: AbortSignal.timeout(INBOUND_TIMEOUT_MS)
    });

    // Check response status
    if (!response.ok) {
      const errorText = await response.text().catch(() => 'Unable to read error response');

      // Log comprehensive error details
      console.error('Backend rejected email', {
        status: response.status,
        statusText: response.statusText,
        mailbox: mailbox,
        domain: domain,
        timestamp: timestamp,
        size: emailBody.length,
        errorBody: errorText,
        from: message.from,
        headers: Object.fromEntries(response.headers)
      });

      // Throw error to trigger Cloudflare's email delivery failure
      throw new Error(`Backend returned ${response.status}: ${errorText}`);
    }

    // Parse success response
    const result = await response.json();
    console.log('Email forwarded successfully', {
      mailbox: mailbox,
      domain: domain,
      id: result.id,
      size: emailBody.length,
      from: message.from
    });
}
