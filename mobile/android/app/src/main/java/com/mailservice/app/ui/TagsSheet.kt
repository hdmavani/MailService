package com.mailservice.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.mailservice.app.data.Email
import com.mailservice.app.data.TAG_COLORS
import com.mailservice.app.data.TAG_NAME_MAX
import com.mailservice.app.ui.theme.tagColor

/** Puts the account's tags on a message or takes them off, and makes new ones */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TagsSheet(vm: AppViewModel, email: Email, onDismiss: () -> Unit) {
    // The message as it is now: toggling updates it in the view model
    val current = vm.reader?.email?.takeIf { it.id == email.id } ?: email
    val on = current.tags.orEmpty().toSet()
    var name by remember { mutableStateOf("") }
    var color by remember { mutableStateOf("blue") }
    val taken = vm.tags.any { it.name.equals(name.trim(), ignoreCase = true) }

    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(
            Modifier
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .navigationBarsPadding(),
        ) {
            Text("Tags", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(bottom = 8.dp))
            if (vm.tags.isEmpty()) {
                Text(
                    "You have no tags yet. Make one below.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            vm.tags.forEach { tag ->
                val checked = tag.id in on
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable { vm.setTag(current, tag.id, !checked) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Checkbox(checked = checked, onCheckedChange = { vm.setTag(current, tag.id, it) })
                    Box(Modifier.size(10.dp).background(tagColor(tag.color), CircleShape))
                    Spacer(Modifier.width(8.dp))
                    Text(tag.name)
                }
            }
            HorizontalDivider(Modifier.padding(vertical = 12.dp))
            Text("New tag", style = MaterialTheme.typography.labelLarge)
            OutlinedTextField(
                value = name,
                onValueChange = { if (it.length <= TAG_NAME_MAX) name = it },
                placeholder = { Text("Name") },
                singleLine = true,
                isError = taken,
                supportingText = { if (taken) Text("You already have a tag with this name.") },
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
            )
            FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.padding(vertical = 8.dp)) {
                TAG_COLORS.forEach { c ->
                    Box(
                        Modifier
                            .size(28.dp)
                            .background(tagColor(c), CircleShape)
                            .border(
                                width = if (c == color) 3.dp else 0.dp,
                                color = MaterialTheme.colorScheme.onSurface,
                                shape = CircleShape,
                            )
                            .clickable { color = c }
                            .semantics {
                                contentDescription = c
                                selected = c == color
                            },
                    )
                }
            }
            Button(
                onClick = {
                    vm.createTag(current, name, color)
                    name = ""
                },
                enabled = name.isNotBlank() && !taken,
                modifier = Modifier.padding(bottom = 16.dp),
            ) { Text("Create and add") }
        }
    }
}
