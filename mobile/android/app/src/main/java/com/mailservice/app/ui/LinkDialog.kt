package com.mailservice.app.ui

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.mailservice.app.util.LinkCheck

fun openInBrowser(context: Context, url: String): Boolean = try {
    context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addCategory(Intent.CATEGORY_BROWSABLE))
    true
} catch (e: ActivityNotFoundException) {
    false
}

/**
 * Asked before any link from a message opens: shows where it really goes,
 * and offers it without redirects and tracking parameters when those were
 * found (the dashboard's LinkDialog)
 */
@Composable
fun LinkDialog(check: LinkCheck, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val tracked = check.reasons.isNotEmpty() && check.clean != check.original
    fun open(url: String) {
        openInBrowser(context, url)
        onDismiss()
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (tracked) "This link is tracked" else "Open link?") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                check.reasons.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
                Text(if (tracked) "Without tracking it goes to:" else "It goes to:", style = MaterialTheme.typography.labelLarge)
                Text(
                    if (tracked) check.clean else check.original,
                    fontFamily = FontFamily.Monospace,
                    style = MaterialTheme.typography.bodySmall,
                )
                if (tracked) {
                    Text("As written:", style = MaterialTheme.typography.labelLarge)
                    Text(check.original, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = { open(if (tracked) check.clean else check.original) }) {
                Text(if (tracked) "Open without tracking" else "Open")
            }
        },
        dismissButton = {
            Row(Modifier.fillMaxWidth(0.7f), horizontalArrangement = Arrangement.End) {
                TextButton(onClick = {
                    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                    clipboard.setPrimaryClip(ClipData.newPlainText("Link", if (tracked) check.clean else check.original))
                    onDismiss()
                }) { Text("Copy") }
                if (tracked) TextButton(onClick = { open(check.original) }) { Text("Open as written") }
                else TextButton(onClick = onDismiss) { Text("Cancel") }
            }
        },
    )
}
