package com.mailservice.app.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.Forward
import androidx.compose.material.icons.automirrored.outlined.Reply
import androidx.compose.material.icons.automirrored.outlined.ReplyAll
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.DeleteForever
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.RestoreFromTrash
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import com.mailservice.app.data.Attachment
import com.mailservice.app.data.Content
import com.mailservice.app.data.Email
import com.mailservice.app.ui.theme.tagColor
import com.mailservice.app.util.Addresses
import com.mailservice.app.util.Dates
import com.mailservice.app.util.HtmlHardener
import com.mailservice.app.util.LinkCheck
import com.mailservice.app.util.Links
import com.mailservice.app.util.folderOf
import com.mailservice.app.util.humanSize
import kotlinx.coroutines.launch
import java.io.File

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReaderScreen(vm: AppViewModel, state: ReaderState) {
    val email = state.email
    val content = state.content
    val folder = folderOf(email)
    val snackbar = remember { SnackbarHostState() }
    var menu by remember { mutableStateOf(false) }
    var tagsOpen by remember { mutableStateOf(false) }
    var askImages by remember { mutableStateOf(false) }
    var askDelete by remember { mutableStateOf(false) }
    var link by remember { mutableStateOf<LinkCheck?>(null) }
    val context = LocalContext.current
    Notices(vm, snackbar)

    val onLink: (String) -> Unit = { url ->
        when {
            url.startsWith("mailto:", ignoreCase = true) ->
                vm.mailto(url.substring(7).substringBefore('?').let { java.net.URLDecoder.decode(it, "UTF-8") })
            else -> Links.check(url)?.let { link = it } ?: run { vm.notice = "Only web links open from mail." }
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = {},
                navigationIcon = {
                    IconButton(onClick = { vm.back() }) {
                        Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = "Back")
                    }
                },
                actions = {
                    IconButton(onClick = { vm.toggleFavorite(email) }) {
                        Icon(
                            if (email.favorite) Icons.Filled.Star else Icons.Outlined.StarOutline,
                            contentDescription = if (email.favorite) "Remove from favorites" else "Add to favorites",
                            tint = if (email.favorite) Color(0xFFEAB308) else MaterialTheme.colorScheme.onSurface,
                        )
                    }
                    when (folder) {
                        "trash" -> {
                            IconButton(onClick = { vm.move(email, "restore") }) {
                                Icon(Icons.Outlined.RestoreFromTrash, contentDescription = "Restore")
                            }
                            IconButton(onClick = { askDelete = true }) {
                                Icon(Icons.Outlined.DeleteForever, contentDescription = "Delete forever")
                            }
                        }
                        else -> {
                            if (folder == "archive") {
                                IconButton(onClick = { vm.move(email, "inbox") }) {
                                    Icon(Icons.Outlined.Unarchive, contentDescription = "Move to inbox")
                                }
                            } else if (folder != "sent") {
                                IconButton(onClick = { vm.move(email, "archive") }) {
                                    Icon(Icons.Outlined.Archive, contentDescription = "Archive")
                                }
                            }
                            IconButton(onClick = { vm.move(email, "trash") }) {
                                Icon(Icons.Outlined.Delete, contentDescription = "Move to trash")
                            }
                        }
                    }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, contentDescription = "More") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text("Mark unread") }, onClick = {
                                menu = false
                                vm.setRead(email, false)
                                vm.back()
                            })
                            DropdownMenuItem(text = { Text("Tags…") }, onClick = {
                                menu = false
                                tagsOpen = true
                            })
                            if (folder != "sent" && folder != "trash") {
                                if (folder == "spam") {
                                    DropdownMenuItem(text = { Text("Not spam") }, onClick = { menu = false; vm.move(email, "inbox") })
                                } else {
                                    DropdownMenuItem(text = { Text("Spam") }, onClick = { menu = false; vm.move(email, "spam") })
                                }
                                if (folder == "promotions") {
                                    DropdownMenuItem(text = { Text("Move to inbox") }, onClick = { menu = false; vm.move(email, "inbox") })
                                } else if (folder == "inbox") {
                                    DropdownMenuItem(text = { Text("Move to Promotions") }, onClick = { menu = false; vm.move(email, "promotion") })
                                }
                            }
                            if (content != null && folder != "sent") {
                                DropdownMenuItem(text = { Text("Save sender to contacts") }, onClick = {
                                    menu = false
                                    vm.saveSender(content)
                                })
                            }
                        }
                    }
                },
            )
        },
        bottomBar = {
            if (content != null) {
                BottomAppBar {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                        TextButton(onClick = { vm.reply(false) }) {
                            Icon(Icons.AutoMirrored.Outlined.Reply, contentDescription = null)
                            Spacer(Modifier.width(6.dp))
                            Text("Reply")
                        }
                        TextButton(onClick = { vm.reply(true) }) {
                            Icon(Icons.AutoMirrored.Outlined.ReplyAll, contentDescription = null)
                            Spacer(Modifier.width(6.dp))
                            Text("Reply all")
                        }
                        TextButton(onClick = { vm.forward() }) {
                            Icon(Icons.AutoMirrored.Outlined.Forward, contentDescription = null)
                            Spacer(Modifier.width(6.dp))
                            Text("Forward")
                        }
                    }
                }
            }
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState()),
        ) {
            Header(vm, email, content)
            when {
                state.error != null -> Text(state.error!!, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp))
                content == null -> Box(Modifier.fillMaxWidth().padding(32.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator()
                }
                else -> Body(content, state, onLink, onShowImages = { askImages = true })
            }
            if (content != null) {
                Attachments(vm, email, content.attachments.orEmpty().filter { a ->
                    // Images the HTML shows inline aren't listed again
                    a.contentId == null || a.contentId !in state.inline.keys
                })
            }
            Spacer(Modifier.navigationBarsPadding())
        }
    }

    if (tagsOpen) TagsSheet(vm, email) { tagsOpen = false }
    link?.let { LinkDialog(it) { link = null } }
    if (askImages) {
        AlertDialog(
            onDismissRequest = { askImages = false },
            title = { Text("Show images?") },
            text = { Text("Images load from the sender's servers, which tells them you opened this message, when, and roughly where you are.") },
            confirmButton = { TextButton(onClick = { askImages = false; state.showImages = true }) { Text("Show images") } },
            dismissButton = { TextButton(onClick = { askImages = false }) { Text("Cancel") } },
        )
    }
    if (askDelete) {
        AlertDialog(
            onDismissRequest = { askDelete = false },
            title = { Text("Delete forever?") },
            text = { Text("This message is removed from the server for good. It can't be undone.") },
            confirmButton = { TextButton(onClick = { askDelete = false; vm.move(email, "delete") }) { Text("Delete forever") } },
            dismissButton = { TextButton(onClick = { askDelete = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun Header(vm: AppViewModel, email: Email, content: Content?) {
    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        SelectionContainer {
            Text(
                (content?.subject ?: email.subject).ifBlank { "(no subject)" },
                style = MaterialTheme.typography.titleLarge,
            )
        }
        val tags = email.tags.orEmpty().mapNotNull { id -> vm.tags.firstOrNull { it.id == id } }
        if (tags.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                tags.forEach { tag ->
                    Surface(shape = RoundedCornerShape(50), color = tagColor(tag.color).copy(alpha = 0.18f)) {
                        Row(Modifier.padding(horizontal = 8.dp, vertical = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.size(8.dp).background(tagColor(tag.color), CircleShape))
                            Spacer(Modifier.width(4.dp))
                            Text(tag.name, style = MaterialTheme.typography.labelMedium)
                        }
                    }
                }
            }
        }
        val from = content?.from ?: email.sender
        SelectionContainer {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(Addresses.displayName(from), fontWeight = FontWeight.SemiBold)
                val address = Addresses.address(from)
                if (address != Addresses.displayName(from)) {
                    Text(address, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                content?.to?.takeIf { it.isNotBlank() }?.let { HeaderLine("To", it) }
                content?.cc?.takeIf { it.isNotBlank() }?.let { HeaderLine("Cc", it) }
                content?.replyTo?.takeIf { it.isNotBlank() && Addresses.address(it) != address }?.let { HeaderLine("Reply to", it) }
                Text(
                    Dates.long(email.receivedAt),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (email.has("failed")) {
            Text("This message wasn't sent.", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
    }
    HorizontalDivider(thickness = 0.5.dp)
}

@Composable
private fun HeaderLine(label: String, value: String) {
    Text(
        "$label: $value",
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        maxLines = 4,
        overflow = TextOverflow.Ellipsis,
    )
}

@Composable
private fun Body(content: Content, state: ReaderState, onLink: (String) -> Unit, onShowImages: () -> Unit) {
    val html = content.html
    if (html.isNullOrBlank()) {
        PlainText(content.text, onLink)
        return
    }
    if (HtmlHardener.hasRemoteContent(html) && !state.showImages) {
        Surface(
            color = MaterialTheme.colorScheme.secondaryContainer,
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClick = onShowImages),
        ) {
            Row(Modifier.padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Image, contentDescription = null)
                Spacer(Modifier.width(10.dp))
                Text("Images are hidden to protect your privacy.", Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                Text("Show", fontWeight = FontWeight.SemiBold, style = MaterialTheme.typography.labelLarge)
            }
        }
    }
    val document = remember(html, state.inline, state.showImages) {
        HtmlHardener.document(html, state.inline, state.showImages)
    }
    MessageWebView(document, state.showImages, onLink, Modifier.fillMaxWidth())
}

private val urlPattern = Regex("""(?i)\b(https?://[^\s<>"']+[^\s<>"'.,;:!?)\]])""")

@Composable
private fun PlainText(text: String, onLink: (String) -> Unit) {
    val annotated: AnnotatedString = remember(text) {
        buildAnnotatedString {
            var last = 0
            for (m in urlPattern.findAll(text)) {
                append(text.substring(last, m.range.first))
                val url = m.value
                pushLink(
                    LinkAnnotation.Clickable(
                        tag = url,
                        styles = TextLinkStyles(SpanStyle(textDecoration = TextDecoration.Underline)),
                    ) { onLink(url) }
                )
                append(url)
                pop()
                last = m.range.last + 1
            }
            append(text.substring(last))
        }
    }
    SelectionContainer {
        Text(annotated, modifier = Modifier.padding(16.dp), style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun Attachments(vm: AppViewModel, email: Email, attachments: List<Attachment>) {
    if (attachments.isEmpty()) return
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf<Int?>(null) }

    fun handle(a: Attachment, share: Boolean) {
        if (busy != null) return
        busy = a.index
        scope.launch {
            val file = vm.download(email, a.index, a.filename.ifBlank { "attachment-${a.index + 1}" })
            busy = null
            if (file != null && !hand(context, file, a.contentType, share)) {
                vm.notice = "No app on this phone opens ${a.contentType.substringBefore(';')} files."
            }
        }
    }

    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("${attachments.size} attachment${if (attachments.size == 1) "" else "s"}", style = MaterialTheme.typography.labelLarge)
        attachments.forEach { a ->
            OutlinedCard(Modifier.fillMaxWidth().clickable { handle(a, share = false) }) {
                Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.AttachFile, contentDescription = null)
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(a.filename.ifBlank { "attachment-${a.index + 1}" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(
                            humanSize(a.sizeBytes),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (busy == a.index) {
                        CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    } else {
                        IconButton(onClick = { handle(a, share = true) }) {
                            Icon(Icons.Outlined.Share, contentDescription = "Share")
                        }
                    }
                }
            }
        }
    }
}

// Gives a downloaded attachment to another app to view or share. The app
// never renders attachments itself.
private fun hand(context: Context, file: File, contentType: String, share: Boolean): Boolean {
    val uri = FileProvider.getUriForFile(context, context.packageName + ".files", file)
    val type = contentType.substringBefore(';').trim().ifEmpty { "application/octet-stream" }
    val intent = if (share) {
        Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM, uri)
    } else {
        Intent(Intent.ACTION_VIEW).setDataAndType(uri, type)
    }.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    return try {
        context.startActivity(Intent.createChooser(intent, null))
        true
    } catch (e: ActivityNotFoundException) {
        false
    }
}
