import SwiftUI
import WebKit

// Shows a message's HTML (already through HTMLHardener) with nothing able to
// run or reach the network: JavaScript is off, a content rule list blocks
// every network load (or all but https images once the person chose Show
// images), nothing is stored, and every navigation but the first load is
// cancelled. Link taps go to onLink instead.
struct MessageWebView: UIViewRepresentable {
    let html: String
    let allowImages: Bool
    let onLink: (URL) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onLink: onLink)
    }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        config.dataDetectorTypes = []
        config.allowsInlineMediaPlayback = false
        config.mediaTypesRequiringUserActionForPlayback = .all
        config.suppressesIncrementalRendering = true

        let webView = WKWebView(frame: .zero, configuration: config)
        webView.navigationDelegate = context.coordinator
        webView.uiDelegate = context.coordinator
        // A link preview would load the page
        webView.allowsLinkPreview = false
        webView.isOpaque = false
        webView.backgroundColor = .white
        context.coordinator.webView = webView
        context.coordinator.render(html: html, allowImages: allowImages)
        return webView
    }

    func updateUIView(_ webView: WKWebView, context: Context) {
        context.coordinator.onLink = onLink
        context.coordinator.render(html: html, allowImages: allowImages)
    }

    static func dismantleUIView(_ webView: WKWebView, coordinator: Coordinator) {
        webView.stopLoading()
        webView.navigationDelegate = nil
        webView.uiDelegate = nil
    }

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate {
        var onLink: (URL) -> Void
        weak var webView: WKWebView?
        private var renderedHTML: String?
        private var renderedImages = false
        private var renderID = 0

        init(onLink: @escaping (URL) -> Void) {
            self.onLink = onLink
        }

        func render(html: String, allowImages: Bool) {
            if html == renderedHTML && allowImages == renderedImages { return }
            renderedHTML = html
            renderedImages = allowImages
            renderID += 1
            let id = renderID
            Task { @MainActor in
                let rules = await ContentRules.list(allowImages: allowImages)
                guard id == self.renderID, let webView = self.webView else { return }
                let controller = webView.configuration.userContentController
                controller.removeAllContentRuleLists()
                if let rules {
                    controller.add(rules)
                }
                // No base URL: relative links lead nowhere, and the page has
                // no origin to send anything to
                webView.loadHTMLString(html, baseURL: nil)
            }
        }

        func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let url = navigationAction.request.url else { return .cancel }
            // The message itself, as loadHTMLString puts it in the main frame
            if navigationAction.navigationType == .other,
               url.absoluteString == "about:blank",
               navigationAction.targetFrame?.isMainFrame ?? false {
                return .allow
            }
            if navigationAction.navigationType == .linkActivated {
                onLink(url)
            }
            return .cancel
        }

        // target="_blank" links ask for a new window: treat them as taps
        func webView(
            _ webView: WKWebView,
            createWebViewWith configuration: WKWebViewConfiguration,
            for navigationAction: WKNavigationAction,
            windowFeatures: WKWindowFeatures
        ) -> WKWebView? {
            if let url = navigationAction.request.url {
                onLink(url)
            }
            return nil
        }
    }
}

// Compiled content rule lists, one per mode
@MainActor
enum ContentRules {
    private static var cache: [Bool: WKContentRuleList] = [:]

    // Every network load blocked. Content-rule regexes have no alternation
    // (|), so each scheme gets its own rule.
    private static let blockAll = """
    [{"trigger":{"url-filter":"^https?://"},"action":{"type":"block"}},
     {"trigger":{"url-filter":"^wss?://"},"action":{"type":"block"}},
     {"trigger":{"url-filter":"^ftp://"},"action":{"type":"block"}}]
    """

    // The same, then https images let through
    private static let imagesOnly = """
    [{"trigger":{"url-filter":"^https?://"},"action":{"type":"block"}},
     {"trigger":{"url-filter":"^wss?://"},"action":{"type":"block"}},
     {"trigger":{"url-filter":"^ftp://"},"action":{"type":"block"}},
     {"trigger":{"url-filter":"^https://","resource-type":["image"]},"action":{"type":"ignore-previous-rules"}}]
    """

    static func list(allowImages: Bool) async -> WKContentRuleList? {
        if let cached = cache[allowImages] { return cached }
        let defaultStore: WKContentRuleListStore? = WKContentRuleListStore.default()
        guard let store = defaultStore else { return nil }
        let identifier = allowImages ? "mailservice-images" : "mailservice-blocked"
        let source = allowImages ? imagesOnly : blockAll
        let compiled = try? await store.compileContentRuleList(forIdentifier: identifier, encodedContentRuleList: source)
        if let compiled {
            cache[allowImages] = compiled
        }
        return compiled
    }
}
