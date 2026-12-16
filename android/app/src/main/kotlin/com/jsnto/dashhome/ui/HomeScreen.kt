package com.jsnto.dashhome.ui

import android.content.Intent
import android.net.Uri
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.OpenInNew
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.DashApi

/**
 * The Home Assistant dashboard embed (the web's HAPage embed section, the
 * app's HA WebView surface): the real Home Assistant dashboard, same
 * embed as the web's HA page. The URL comes from GET /api/ha/embed-url
 * (assembled server-side, token only when the board enables token_url) and
 * is shown in a WebView - a top-level view, so HA's X-Frame-Options
 * header does not block it the way it can block the web's cross-origin
 * iframe.
 *
 * [showTitle] hides the in-content "Home" title; the HA module's page
 * carries the title in its card head instead, so it does not appear
 * twice.
 *
 * [refreshKey] re-fetches the embed URL when it changes: the server
 * assembles the URL from the saved HA connection settings, so a settings
 * save that changes them (without changing the integration status) must
 * re-fetch in place (the web's configSaves re-fetch).
 */
// SetJavaScriptEnabled is deliberate here (suppressed, not "fixed"):
// the HA dashboard is a JavaScript app - without JS the embedded page
// renders nothing (same reason the web's iframe embed needs it). The
// exposure is bounded: the WebView only ever loads the HA URL the
// backend assembles, and its client keeps in-app only http(s) navigation
// (anything else hands off to the default browser).
@Suppress("SetJavaScriptEnabled")
@Composable
fun HomeScreen(
    showTitle: Boolean = true,
    refreshKey: Int = 0,
) {
    val context = LocalContext.current

    // Embed URL lifecycle: fetching / loaded / error; [embedKey] remounts
    // the WebView so Reload re-fetches the URL and reloads the frame.
    var embedKey by rememberSaveable { mutableIntStateOf(0) }
    var url by remember(embedKey, refreshKey) { mutableStateOf<String?>(null) }
    var err by remember(embedKey, refreshKey) { mutableStateOf<ApiException?>(null) }
    var loading by remember(embedKey, refreshKey) { mutableStateOf(true) }
    LaunchedEffect(DashApi.baseUrl, embedKey, refreshKey) {
        loading = true
        err = null
        url = null
        try {
            url = DashApi.getHAAEmbedUrl()
        } catch (e: ApiException) {
            err = e
        } finally {
            loading = false
        }
    }

    Column(modifier = Modifier.fillMaxSize().padding(12.dp)) {
        Row(modifier = Modifier.fillMaxWidth()) {
            if (showTitle) {
                Text(
                    text = "Home",
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.weight(1f),
                )
            } else {
                // Title lives in the drill-down app bar; keep the actions
                // right-aligned.
                Spacer(Modifier.weight(1f))
            }
            if (url != null && err == null) {
                TextButton(
                    onClick = { openInBrowser(context, url!!) },
                    // The embed rides the HA page's card: the card's
                    // accent ink (the web's --accent-ink), not the
                    // ground's accent.
                    colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.tertiary),
                ) {
                    Icon(
                        imageVector = Icons.Filled.OpenInNew,
                        contentDescription = "Open in browser",
                        modifier = Modifier.padding(end = 4.dp),
                    )
                    Text("Browser")
                }
                IconButton(onClick = { embedKey++ }) {
                    Icon(
                        imageVector = Icons.Filled.Refresh,
                        contentDescription = "Reload",
                    )
                }
            }
        }

        when {
            err != null -> ErrorNote(err!!, color = MaterialTheme.colorScheme.error)
            // The embed rides the HA page's card: the muted card ink
            // (Note's and LoadingRow's default is the page-ground tone).
            loading -> LoadingRow(color = MaterialTheme.colorScheme.onSurfaceVariant)
            url != null -> {
                val u = url!!
                AndroidView(
                    factory = {
                        WebView(context).apply {
                            // The HA dashboard is a JavaScript app (same as
                            // the web's iframe) - without JS it renders
                            // nothing; domStorage keeps HA's own session.
                            settings.javaScriptEnabled = true
                            settings.domStorageEnabled = true
                            // Stay in-app for http(s) navigation (HA routes);
                            // anything else goes to the default browser.
                            webViewClient = object : WebViewClient() {
                                override fun shouldOverrideUrlLoading(
                                    view: WebView,
                                    request: android.webkit.WebResourceRequest,
                                ): Boolean {
                                    val uri = request.url
                                    return if (uri.scheme == "http" || uri.scheme == "https") {
                                        false
                                    } else {
                                        try {
                                            context.startActivity(
                                                Intent(Intent.ACTION_VIEW, uri),
                                            )
                                        } catch (e: Exception) {
                                            // Unhandled scheme; the WebView keeps working.
                                        }
                                        true
                                    }
                                }
                            }
                            // First load happens here; the composable key
                            // (embedKey) remounts this view on Reload.
                            loadUrl(u)
                        }
                    },
                    onRelease = { it.destroy() },
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f),
                )
            }
            else -> Note(
                "No Home Assistant configured on the server.",
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** Opens the embed URL in the system browser (the web's "new tab" escape). */
private fun openInBrowser(context: android.content.Context, url: String) {
    try {
        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
    } catch (e: Exception) {
        // No browser available; the in-app WebView keeps working.
    }
}
