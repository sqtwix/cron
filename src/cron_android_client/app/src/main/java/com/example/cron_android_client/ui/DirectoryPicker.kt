package com.example.cron_android_client.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.example.cron_android_client.data.DirectoryItem
import com.example.cron_android_client.data.DirectoryPage
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

@Composable
internal fun DirectoryPicker(
    title: String,
    multiple: Boolean,
    initial: List<DirectoryItem>,
    load: suspend (query: String, offset: Int) -> DirectoryPage,
    onDismiss: () -> Unit,
    onSelected: (List<DirectoryItem>) -> Unit
) {
    var selected by remember { mutableStateOf(initial.associateBy { it.id }) }
    var query by remember { mutableStateOf("") }
    var rows by remember { mutableStateOf<List<DirectoryItem>>(emptyList()) }
    var nextOffset by remember { mutableStateOf<Int?>(null) }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var pageError by remember { mutableStateOf<String?>(null) }
    var retry by remember { mutableStateOf(0) }
    var pageRetry by remember { mutableStateOf(0) }

    LaunchedEffect(query, retry) {
        rows = emptyList()
        nextOffset = null
        error = null
        pageError = null
        loading = true
        try {
            delay(250)
            val page = load(query, 0)
            rows = page.items
            nextOffset = page.nextOffset
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Unable to load the directory."
        } finally {
            loading = false
        }
    }
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(
            shape = MaterialTheme.shapes.large,
            modifier = Modifier.widthIn(max = 560.dp).fillMaxWidth(.94f).fillMaxHeight(.83f),
            tonalElevation = 3.dp
        ) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(title, style = MaterialTheme.typography.headlineSmall)
                OutlinedTextField(
                    value = query,
                    onValueChange = {
                        if (it.length <= 80) {
                            query = it
                            rows = emptyList()
                            nextOffset = null
                            loading = true
                            error = null
                        }
                    },
                    label = { Text("Search") },
                    singleLine = true,
                    trailingIcon = {
                        if (query.isNotEmpty()) TextButton(onClick = {
                            query = ""
                            rows = emptyList()
                            nextOffset = null
                            loading = true
                            error = null
                        }) { Text("Clear") }
                    },
                    modifier = Modifier.fillMaxWidth()
                )
                if (multiple) {
                    Text(selected.size.toString() + " selected", style = MaterialTheme.typography.bodySmall)
                }
                when {
                    loading -> Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator()
                    }
                    error != null -> Column(Modifier.weight(1f), verticalArrangement = Arrangement.Center) {
                        Text(error.orEmpty(), color = MaterialTheme.colorScheme.error)
                        TextButton(onClick = { retry++ }) { Text("Try again") }
                    }
                    rows.isEmpty() -> Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        Text("No matching items", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    else -> LazyColumn(Modifier.weight(1f)) {
                        items(rows, key = { it.id }) { row ->
                            val checked = row.id in selected
                            ListItem(
                                headlineContent = { Text(row.label) },
                                supportingContent = if (row.detail.isNotBlank()) ({ Text(row.detail) }) else null,
                                trailingContent = {
                                    if (multiple) Checkbox(checked = checked, onCheckedChange = null)
                                    else RadioButton(selected = checked, onClick = null)
                                },
                                modifier = Modifier.clickable {
                                    if (multiple) {
                                        selected = if (checked) selected - row.id else selected + (row.id to row)
                                    } else {
                                        onSelected(listOf(row))
                                    }
                                }
                            )
                        }
                        nextOffset?.let { offset ->
                            item(key = "more-" + offset) {
                                LaunchedEffect(query, offset, pageRetry) {
                                    pageError = null
                                    try {
                                        val page = load(query, offset)
                                        rows = (rows + page.items).distinctBy { it.id }
                                        nextOffset = page.nextOffset
                                    } catch (e: CancellationException) {
                                        throw e
                                    } catch (e: Exception) {
                                        pageError = e.message ?: "Unable to load more."
                                    }
                                }
                                if (pageError == null) {
                                    Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
                                        CircularProgressIndicator()
                                    }
                                } else {
                                    Text(pageError.orEmpty(), color = MaterialTheme.colorScheme.error)
                                    TextButton(onClick = { pageRetry++ }) { Text("Retry page") }
                                }
                            }
                        }
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    TextButton(onClick = onDismiss) { Text("Cancel") }
                    if (multiple) TextButton(onClick = { onSelected(selected.values.toList()) }) { Text("Done") }
                }
            }
        }
    }
}
