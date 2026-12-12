package com.mailservice.app.ui

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuAnchorType
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.mailservice.app.data.Contact
import com.mailservice.app.util.Addresses
import com.mailservice.app.util.humanSize

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposeScreen(vm: AppViewModel, state: ComposeState) {
    val snackbar = remember { SnackbarHostState() }
    var menu by remember { mutableStateOf(false) }
    var askClose by remember { mutableStateOf(false) }
    Notices(vm, snackbar)

    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { uris ->
        uris.forEach(vm::addFile)
    }

    fun close() {
        if (state.sending) return
        if (state.changed) askClose = true else vm.back()
    }
    BackHandler { close() }

    val title = when {
        state.draft.quoteIsForward -> "Forward"
        state.draft.inReplyTo != null -> "Reply"
        state.draft.replacesDraftId != null -> "Draft"
        else -> "New message"
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(title) },
                navigationIcon = {
                    IconButton(onClick = { close() }) { Icon(Icons.Outlined.Close, contentDescription = "Close") }
                },
                actions = {
                    IconButton(onClick = { pick.launch("*/*") }, enabled = !state.sending) {
                        Icon(Icons.Outlined.AttachFile, contentDescription = "Attach files")
                    }
                    if (state.sending) {
                        Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                        }
                    } else {
                        IconButton(onClick = { vm.send() }) {
                            Icon(Icons.AutoMirrored.Outlined.Send, contentDescription = "Send")
                        }
                    }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, contentDescription = "More") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(
                                text = { Text("Save draft") },
                                enabled = !state.sending,
                                onClick = {
                                    menu = false
                                    vm.saveDraft(thenClose = false)
                                },
                            )
                            if (!state.showCcBcc) {
                                DropdownMenuItem(text = { Text("Add Cc and Bcc") }, onClick = {
                                    menu = false
                                    state.showCcBcc = true
                                })
                            }
                        }
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .imePadding()
                .verticalScroll(rememberScrollState()),
        ) {
            state.error?.let {
                Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
            }
            FromField(vm, state)
            RecipientField("To", state.to, { state.to = it }, vm.contacts)
            if (state.showCcBcc) {
                RecipientField("Cc", state.cc, { state.cc = it }, vm.contacts)
                RecipientField("Bcc", state.bcc, { state.bcc = it }, vm.contacts)
            }
            PlainField(
                value = state.subject,
                onValueChange = { state.subject = it },
                placeholder = "Subject",
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences, imeAction = ImeAction.Next),
            )
            HorizontalDivider(thickness = 0.5.dp)
            TextField(
                value = state.body,
                onValueChange = { state.body = it },
                placeholder = { Text("Write your message") },
                minLines = 8,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                colors = clearColors(),
                modifier = Modifier.fillMaxWidth(),
            )

            if (state.files.isNotEmpty() || state.preparing) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    state.files.toList().forEach { f ->
                        OutlinedCard(Modifier.fillMaxWidth()) {
                            Row(Modifier.padding(start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                                Icon(Icons.Outlined.AttachFile, contentDescription = null)
                                Spacer(Modifier.width(8.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(f.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    if (f.size >= 0) {
                                        Text(humanSize(f.size), style = MaterialTheme.typography.bodySmall)
                                    }
                                }
                                IconButton(onClick = { state.files.remove(f) }, enabled = !state.sending) {
                                    Icon(Icons.Outlined.Close, contentDescription = "Remove ${f.name}")
                                }
                            }
                        }
                    }
                    if (state.preparing) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                            Spacer(Modifier.width(8.dp))
                            Text("Getting the original's attachments…", style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
            }

            val quote = state.draft.quoteText
            val header = state.draft.quoteHeader
            if (quote != null && header != null) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable { state.includeQuote = !state.includeQuote }
                        .padding(horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Checkbox(checked = state.includeQuote, onCheckedChange = { state.includeQuote = it })
                    Text(if (state.draft.quoteIsForward) "Include the forwarded message" else "Include the original message")
                }
                if (state.includeQuote) {
                    Text(
                        header + "\n\n" + quote.lines().take(40).joinToString("\n") + if (quote.lines().size > 40) "\n…" else "",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 24.dp),
                    )
                }
            }
        }
    }

    if (askClose) {
        AlertDialog(
            onDismissRequest = { askClose = false },
            title = { Text("Keep this message?") },
            text = { Text("Save it to Drafts to finish later, or discard it.") },
            confirmButton = {
                TextButton(onClick = {
                    askClose = false
                    vm.saveDraft(thenClose = true)
                }) { Text("Save draft") }
            },
            dismissButton = {
                Row {
                    TextButton(onClick = {
                        askClose = false
                        vm.back()
                    }) { Text("Discard") }
                    TextButton(onClick = { askClose = false }) { Text("Keep writing") }
                }
            },
        )
    }
}

@Composable
private fun clearColors() = TextFieldDefaults.colors(
    focusedContainerColor = Color.Transparent,
    unfocusedContainerColor = Color.Transparent,
    disabledContainerColor = Color.Transparent,
    focusedIndicatorColor = Color.Transparent,
    unfocusedIndicatorColor = Color.Transparent,
)

@Composable
private fun PlainField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    keyboardOptions: KeyboardOptions,
    modifier: Modifier = Modifier,
    prefix: String? = null,
) {
    TextField(
        value = value,
        onValueChange = onValueChange,
        placeholder = { Text(placeholder) },
        prefix = prefix?.let { { Text("$it  ", color = MaterialTheme.colorScheme.onSurfaceVariant) } },
        singleLine = true,
        keyboardOptions = keyboardOptions,
        colors = clearColors(),
        modifier = modifier.fillMaxWidth(),
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FromField(vm: AppViewModel, state: ComposeState) {
    val choices = vm.sendable
    var open by remember { mutableStateOf(false) }
    if (choices.size <= 1) {
        Text(
            "From  " + state.from.ifEmpty { "no address can send yet" },
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
        )
    } else {
        ExposedDropdownMenuBox(expanded = open, onExpandedChange = { open = it }) {
            TextField(
                value = state.from,
                onValueChange = {},
                readOnly = true,
                prefix = { Text("From  ", color = MaterialTheme.colorScheme.onSurfaceVariant) },
                singleLine = true,
                colors = clearColors(),
                modifier = Modifier
                    .fillMaxWidth()
                    .menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable),
            )
            ExposedDropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                choices.forEach { address ->
                    DropdownMenuItem(text = { Text(address) }, onClick = {
                        state.pickFrom(address)
                        open = false
                    })
                }
            }
        }
    }
    HorizontalDivider(thickness = 0.5.dp)
}

// To, Cc or Bcc: comma-separated addresses, with the account's contacts
// suggested for the one being typed
@Composable
private fun RecipientField(label: String, value: String, onChange: (String) -> Unit, contacts: List<Contact>) {
    var focused by remember { mutableStateOf(false) }
    val suggestions = remember(value, contacts) {
        Addresses.suggest(contacts, Addresses.lastToken(value), value)
    }
    PlainField(
        value = value,
        onValueChange = onChange,
        placeholder = "",
        prefix = label,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next, autoCorrectEnabled = false),
        modifier = Modifier.onFocusChanged { focused = it.isFocused },
    )
    if (focused && suggestions.isNotEmpty()) {
        Column(Modifier.fillMaxWidth()) {
            suggestions.forEach { c ->
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable { onChange(Addresses.replaceLastToken(value, c)) }
                        .padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.Outlined.Person, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.width(12.dp))
                    Column {
                        if (c.name.isNotBlank()) Text(c.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(
                            c.email,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
    HorizontalDivider(thickness = 0.5.dp)
}
