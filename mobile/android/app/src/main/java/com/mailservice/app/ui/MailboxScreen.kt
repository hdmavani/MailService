package com.mailservice.app.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material3.Switch
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Label
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.AllInbox
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Drafts
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Inbox
import androidx.compose.material.icons.outlined.LocalOffer
import androidx.compose.material.icons.outlined.Menu
import androidx.compose.material.icons.outlined.Report
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.StarOutline
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.Badge
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.NavigationDrawerItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberDrawerState
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.mailservice.app.data.Email
import com.mailservice.app.ui.theme.tagColor
import com.mailservice.app.util.Addresses
import com.mailservice.app.util.Dates
import com.mailservice.app.util.folderOf
import kotlinx.coroutines.launch

private data class FolderEntry(val view: MailView, val icon: ImageVector)

private val folders = listOf(
    FolderEntry(MailView.INBOX, Icons.Outlined.Inbox),
    FolderEntry(MailView("Favorites", folder = "all", favorites = true), Icons.Outlined.StarOutline),
    FolderEntry(MailView("Sent", folder = "sent"), Icons.AutoMirrored.Outlined.Send),
    FolderEntry(MailView("Drafts", folder = "drafts"), Icons.Outlined.Drafts),
    FolderEntry(MailView("Archive", folder = "archive"), Icons.Outlined.Archive),
    FolderEntry(MailView("Promotions", folder = "promotions"), Icons.Outlined.LocalOffer),
    FolderEntry(MailView("Spam", folder = "spam"), Icons.Outlined.Report),
    FolderEntry(MailView("Trash", folder = "trash"), Icons.Outlined.Delete),
)

/** Shows the view model's notices as snackbars */
@Composable
fun Notices(vm: AppViewModel, host: SnackbarHostState) {
    LaunchedEffect(vm.notice) {
        val text = vm.notice ?: return@LaunchedEffect
        vm.notice = null
        host.showSnackbar(text)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MailboxScreen(vm: AppViewModel) {
    val drawer = rememberDrawerState(DrawerValue.Closed)
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    var searching by remember(vm.view) { mutableStateOf(false) }
    Notices(vm, snackbar)

    ModalNavigationDrawer(
        drawerState = drawer,
        drawerContent = {
            Drawer(vm) { view ->
                scope.launch { drawer.close() }
                vm.select(view)
            }
        },
    ) {
        Scaffold(
            topBar = {
                TopAppBar(
                    navigationIcon = {
                        IconButton(onClick = { scope.launch { drawer.open() } }) {
                            Icon(Icons.Outlined.Menu, contentDescription = "Folders")
                        }
                    },
                    title = {
                        if (searching) {
                            TextField(
                                value = vm.search,
                                onValueChange = { vm.search = it },
                                placeholder = { Text("Search ${vm.view.title}") },
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                                keyboardActions = KeyboardActions(onSearch = { vm.reload() }),
                                colors = TextFieldDefaults.colors(
                                    focusedContainerColor = Color.Transparent,
                                    unfocusedContainerColor = Color.Transparent,
                                ),
                                modifier = Modifier.fillMaxWidth(),
                            )
                        } else {
                            Text(vm.view.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    },
                    actions = {
                        if (searching) {
                            IconButton(onClick = {
                                searching = false
                                if (vm.search.isNotEmpty()) {
                                    vm.search = ""
                                    vm.reload()
                                }
                            }) { Icon(Icons.Outlined.Close, contentDescription = "Close search") }
                        } else {
                            IconButton(onClick = { searching = true }) {
                                Icon(Icons.Outlined.Search, contentDescription = "Search")
                            }
                        }
                    },
                )
            },
            floatingActionButton = {
                ExtendedFloatingActionButton(
                    onClick = { vm.openCompose(com.mailservice.app.util.ComposeDraft()) },
                    icon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                    text = { Text("Compose") },
                )
            },
            snackbarHost = { SnackbarHost(snackbar) },
        ) { padding ->
            PullToRefreshBox(
                isRefreshing = vm.refreshing,
                onRefresh = { vm.reload(pull = true) },
                modifier = Modifier
                    .fillMaxSize()
                    .padding(padding),
            ) {
                EmailList(vm)
            }
        }
    }
}

@Composable
private fun EmailList(vm: AppViewModel) {
    val state = rememberLazyListState()

    // Load the next page as the end comes into view
    LaunchedEffect(state, vm.view) {
        snapshotFlow { state.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }
            .collect { last -> if (last >= vm.emails.size - 10) vm.loadMore() }
    }

    LazyColumn(state = state, modifier = Modifier.fillMaxSize()) {
        vm.listError?.let { message ->
            item(key = "error") {
                Text(
                    message,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(16.dp),
                )
            }
        }
        if (vm.emails.isEmpty() && !vm.loading && vm.listError == null) {
            item(key = "empty") {
                Text(
                    if (vm.search.isBlank()) "Nothing in ${vm.view.title}." else "No messages match “${vm.search}”.",
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(24.dp),
                )
            }
        }
        items(vm.emails, key = { it.id }) { email ->
            SwipeRow(vm, email)
            HorizontalDivider(thickness = 0.5.dp, color = MaterialTheme.colorScheme.outlineVariant)
        }
    }
}

// Swipe right to archive (or back to the inbox), left to trash. Mail in the
// trash isn't swiped: deleting for good is asked for in the reader.
@Composable
private fun SwipeRow(vm: AppViewModel, email: Email) {
    val folder = folderOf(email)
    if (folder == "trash" || folder == "drafts") {
        EmailRow(vm, email)
        return
    }
    val startAction = if (folder == "archive") "inbox" else "archive"
    val swipe = rememberSwipeToDismissBoxState()
    val scope = rememberCoroutineScope()
    SwipeToDismissBox(
        state = swipe,
        onDismiss = { value ->
            when (value) {
                SwipeToDismissBoxValue.StartToEnd -> vm.move(email, startAction)
                SwipeToDismissBoxValue.EndToStart -> vm.move(email, "trash")
                SwipeToDismissBoxValue.Settled -> Unit
            }
            // The list removes the row; if the move fails it comes back settled
            scope.launch { swipe.reset() }
        },
        backgroundContent = {
            val toStart = swipe.dismissDirection == SwipeToDismissBoxValue.EndToStart
            Row(
                Modifier
                    .fillMaxSize()
                    .background(if (toStart) Color(0xFFDC2626) else Color(0xFF2563EB))
                    .padding(horizontal = 24.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = if (toStart) Arrangement.End else Arrangement.Start,
            ) {
                Icon(
                    when {
                        toStart -> Icons.Outlined.Delete
                        startAction == "inbox" -> Icons.Outlined.Unarchive
                        else -> Icons.Outlined.Archive
                    },
                    contentDescription = null,
                    tint = Color.White,
                )
            }
        },
    ) {
        EmailRow(vm, email)
    }
}

@Composable
private fun EmailRow(vm: AppViewModel, email: Email) {
    val unread = !email.isRead
    val outgoing = email.mailbox == "sent" || email.mailbox == "drafts"
    val who = if (outgoing) {
        "To: " + email.recipients.orEmpty().joinToString(", ") { Addresses.displayName(it) }.ifEmpty { "(no recipients)" }
    } else {
        Addresses.displayName(email.sender)
    }
    val tagsById = vm.tags.associateBy { it.id }

    Row(
        Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surface)
            .clickable { vm.open(email) }
            .padding(start = 12.dp, top = 10.dp, bottom = 10.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier
                .size(8.dp)
                .background(if (unread) MaterialTheme.colorScheme.primary else Color.Transparent, CircleShape),
        )
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    who,
                    fontWeight = if (unread) FontWeight.Bold else FontWeight.Normal,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (email.has("failed")) {
                    Text("Not sent", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.labelSmall)
                    Spacer(Modifier.width(6.dp))
                }
                Text(
                    Dates.short(email.receivedAt),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Text(
                email.subject.ifBlank { "(no subject)" },
                fontWeight = if (unread) FontWeight.SemiBold else FontWeight.Normal,
                style = MaterialTheme.typography.bodyMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val tags = email.tags.orEmpty().mapNotNull { tagsById[it] }
            if (tags.isNotEmpty()) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
                    tags.take(4).forEach { tag ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.size(8.dp).background(tagColor(tag.color), CircleShape))
                            Spacer(Modifier.width(4.dp))
                            Text(tag.name, style = MaterialTheme.typography.labelSmall, maxLines = 1)
                        }
                    }
                }
            }
        }
        IconButton(onClick = { vm.toggleFavorite(email) }) {
            Icon(
                if (email.favorite) Icons.Filled.Star else Icons.Outlined.StarOutline,
                contentDescription = if (email.favorite) "Remove from favorites" else "Add to favorites",
                tint = if (email.favorite) Color(0xFFEAB308) else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun Drawer(vm: AppViewModel, onSelect: (MailView) -> Unit) {
    ModalDrawerSheet {
        Column(
            Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 12.dp, vertical = 16.dp),
        ) {
            Text(
                vm.me?.user?.username ?: vm.username,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.padding(horizontal = 16.dp),
            )
            Text(
                vm.server.removePrefix("https://"),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
            )
            for (entry in folders) {
                NavigationDrawerItem(
                    label = { Text(entry.view.title) },
                    icon = { Icon(entry.icon, contentDescription = null) },
                    selected = vm.view == entry.view,
                    badge = {
                        if (entry.view == MailView.INBOX && vm.inboxUnread > 0) Badge { Text(vm.inboxUnread.toString()) }
                    },
                    onClick = { onSelect(entry.view) },
                )
            }

            if (vm.inboxes.size > 1) {
                Section("Inboxes")
                for (inbox in vm.inboxes) {
                    val view = MailView(inbox.address, address = inbox.address)
                    NavigationDrawerItem(
                        label = { Text(inbox.address, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                        icon = { Icon(Icons.Outlined.AllInbox, contentDescription = null) },
                        selected = vm.view == view,
                        badge = { if (inbox.unread > 0) Text(inbox.unread.toString()) },
                        onClick = { onSelect(view) },
                    )
                }
            }

            if (vm.tags.isNotEmpty()) {
                Section("Tags")
                for (tag in vm.tags) {
                    val view = MailView(tag.name, folder = "all", tagId = tag.id)
                    NavigationDrawerItem(
                        label = { Text(tag.name, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                        icon = { Icon(Icons.AutoMirrored.Outlined.Label, contentDescription = null, tint = tagColor(tag.color)) },
                        selected = vm.view == view,
                        onClick = { onSelect(view) },
                    )
                }
            }

            HorizontalDivider(Modifier.padding(vertical = 12.dp))
            NotificationsItem(vm)
            NavigationDrawerItem(
                label = { Text("Sign out") },
                icon = { Icon(Icons.AutoMirrored.Outlined.Logout, contentDescription = null) },
                selected = false,
                onClick = { vm.signOut() },
            )
        }
    }
}

@Composable
private fun Section(title: String) {
    Text(
        title,
        style = MaterialTheme.typography.labelLarge,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, top = 16.dp, bottom = 8.dp),
    )
}

// New-mail notifications on this phone: asks Android's permission first
// where it's needed (Android 13 and later)
@Composable
private fun NotificationsItem(vm: AppViewModel) {
    val context = LocalContext.current
    fun turnOn() {
        vm.setNotifications(true)
        if (!vm.notificationsOn) {
            Toast.makeText(context, "Allow notifications for MailService in Android's settings.", Toast.LENGTH_LONG).show()
        }
    }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) turnOn()
        else Toast.makeText(context, "Notifications stay off.", Toast.LENGTH_SHORT).show()
    }
    NavigationDrawerItem(
        label = { Text("New-mail notifications") },
        icon = { Icon(Icons.Outlined.Notifications, contentDescription = null) },
        badge = { Switch(checked = vm.notificationsOn, onCheckedChange = null) },
        selected = false,
        onClick = {
            when {
                vm.notificationsOn -> vm.setNotifications(false)
                Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(
                    context, Manifest.permission.POST_NOTIFICATIONS,
                ) != PackageManager.PERMISSION_GRANTED -> ask.launch(Manifest.permission.POST_NOTIFICATIONS)
                else -> turnOn()
            }
        },
    )
}

