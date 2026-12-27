package com.example.cron_android_client.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.example.cron_android_client.data.BusApi
import com.example.cron_android_client.data.Pattern
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private data class EditorTarget(val pattern: Pattern?)

internal val weekdayLabels = listOf("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")

@Composable
fun BusReminderApp(api: BusApi, notificationError: String?, onAccountReady: () -> Unit) {
    var patterns by remember { mutableStateOf<List<Pattern>>(emptyList()) }
    var editor by remember { mutableStateOf<EditorTarget?>(null) }
    var loading by remember { mutableStateOf(true) }
    var loaded by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var busyId by remember { mutableStateOf<Long?>(null) }
    var refresh by remember { mutableStateOf(0) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(refresh) {
        loading = true
        error = null
        try {
            api.ensureAccount()
            onAccountReady()
            patterns = api.patterns()
            loaded = true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Unable to load patterns."
        } finally {
            loading = false
        }
    }

    val target = editor
    if (target != null) {
        PatternEditor(
            api = api,
            pattern = target.pattern,
            onBack = {
                editor = null
                refresh++
            },
            onSaved = { saved ->
                patterns = (patterns.filterNot { it.id == saved.id } + saved).sortedBy { it.id }
                editor = null
                error = null
            },
            onDeleted = { id ->
                patterns = patterns.filterNot { it.id == id }
                editor = null
            }
        )
    } else {
        PatternList(
            patterns = patterns,
            loading = loading,
            loaded = loaded,
            error = error ?: notificationError,
            busy = busyId != null,
            onRefresh = { refresh++ },
            onAdd = { editor = EditorTarget(null) },
            onEdit = { editor = EditorTarget(it) },
            onToggle = { pattern, active ->
                busyId = pattern.id
                error = null
                scope.launch {
                    try {
                        val saved = api.setActive(pattern.id, active)
                        patterns = patterns.map { if (it.id == saved.id) saved else it }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        error = e.message ?: "Unable to update pattern."
                    } finally {
                        busyId = null
                    }
                }
            }
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PatternList(
    patterns: List<Pattern>,
    loading: Boolean,
    loaded: Boolean,
    error: String?,
    busy: Boolean,
    onRefresh: () -> Unit,
    onAdd: () -> Unit,
    onEdit: (Pattern) -> Unit,
    onToggle: (Pattern, Boolean) -> Unit
) {
    val actionsEnabled = !loading && !busy
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("Patterns") },
                actions = {
                    TextButton(onClick = onRefresh, enabled = actionsEnabled) { Text("Refresh") }
                }
            )
        },
        bottomBar = {
            Surface(shadowElevation = 2.dp) {
                Button(
                    onClick = onAdd,
                    enabled = actionsEnabled,
                    modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(16.dp)
                ) { Text("+ Add pattern") }
            }
        }
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            error?.let {
                Text(
                    it, color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)
                )
            }
            if (patterns.isEmpty()) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    if (loading) CircularProgressIndicator()
                    else Text(
                        if (!loaded) "No patterns loaded" else "No patterns yet",
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant
                    )
                }
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    items(patterns, key = { it.id }) { pattern ->
                        PatternCard(pattern, actionsEnabled, { onEdit(pattern) }) { onToggle(pattern, it) }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PatternCard(pattern: Pattern, enabled: Boolean, onEdit: () -> Unit, onToggle: (Boolean) -> Unit) {
    OutlinedCard(onClick = onEdit, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    pattern.name,
                    style = MaterialTheme.typography.titleLarge,
                    modifier = Modifier.weight(1f)
                )
                Switch(checked = pattern.active, enabled = enabled, onCheckedChange = onToggle)
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                pattern.routes.forEach { route ->
                    Surface(
                        color = if (route.available) MaterialTheme.colorScheme.primaryContainer
                            else MaterialTheme.colorScheme.errorContainer,
                        shape = RoundedCornerShape(8.dp)
                    ) {
                        Text(
                            route.label,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                            style = MaterialTheme.typography.labelLarge
                        )
                    }
                }
            }
            if (pattern.routes.any { !it.available }) {
                Text("Some routes are unavailable", color = MaterialTheme.colorScheme.error)
            }
        }
    }
}
