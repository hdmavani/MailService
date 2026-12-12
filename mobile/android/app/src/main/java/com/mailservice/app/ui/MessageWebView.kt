package com.mailservice.app.ui

import android.annotation.SuppressLint
import android.content.Context
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import java.io.ByteArrayInputStream

/**
 * A web view for a message's HTML that can't run anything or contact anyone:
 * JavaScript, file and content access off, every network load blocked unless
 * the reader chose to show images (then https only), no cookies. Link taps
 * go to onLink instead of navigating. The document itself comes from
 * HtmlHardener, which also sets a CSP.
 */
@SuppressLint("ViewConstructor")
private class HardenedWebView(context: Context, var onLink: (String) -> Unit) : WebView(context) {
    @Volatile
    var allowRemote = false
        set(value) {
            field = value
            settings.blockNetworkLoads = !value
            settings.blockNetworkImage = !value
        }
    var shown: String? = null

    init {
        layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        isVerticalScrollBarEnabled = false
        with(settings) {
            javaScriptEnabled = false
            javaScriptCanOpenWindowsAutomatically = false
            setSupportMultipleWindows(false)
            allowFileAccess = false
            allowContentAccess = false
            domStorageEnabled = false
            setGeolocationEnabled(false)
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            cacheMode = WebSettings.LOAD_NO_CACHE
            builtInZoomControls = true
            displayZoomControls = false
            blockNetworkLoads = true
            blockNetworkImage = true
        }
        CookieManager.getInstance().setAcceptThirdPartyCookies(this, false)
        webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                if (request.isForMainFrame && request.hasGesture()) onLink(request.url.toString())
                return true // never navigate away from the message
            }

            override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
                val scheme = request.url.scheme?.lowercase()
                if (scheme == "data") return null
                if (allowRemote && scheme == "https" && !request.isForMainFrame) return null
                return WebResourceResponse("text/plain", "utf-8", 403, "Blocked", emptyMap(), ByteArrayInputStream(ByteArray(0)))
            }
        }
    }
}

@Composable
fun MessageWebView(document: String, allowRemote: Boolean, onLink: (String) -> Unit, modifier: Modifier = Modifier) {
    AndroidView(
        modifier = modifier,
        factory = { context ->
            CookieManager.getInstance().setAcceptCookie(false)
            HardenedWebView(context, onLink)
        },
        update = { view ->
            view.onLink = onLink
            val key = (if (allowRemote) "1" else "0") + document
            if (view.shown != key) {
                view.allowRemote = allowRemote
                view.shown = key
                view.loadDataWithBaseURL(null, document, "text/html", "utf-8", null)
            }
        },
        onRelease = { it.destroy() },
    )
}
