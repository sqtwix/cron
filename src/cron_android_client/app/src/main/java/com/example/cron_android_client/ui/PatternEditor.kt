package com.example.cron_android_client.ui

import android.app.TimePickerDialog
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.example.cron_android_client.data.ApiException
import com.example.cron_android_client.data.BusApi
import com.example.cron_android_client.data.Pattern
import com.example.cron_android_client.data.PatternDraft
import com.example.cron_android_client.data.TimeInterval
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import java.util.Locale

private enum class Picker { ROUTES, STOP }

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun PatternEditor(
    api: BusApi,
    pattern: Pattern?,
    onBack: () -> Unit,
    onSaved: (Pattern) -> Unit,
    onDeleted: (Long) -> Unit
) {
    var draft by remember(pattern?.id) { mutableStateOf(pattern?.let { PatternDraft.from(it) } ?: PatternDraft()) }
    var picker by remember { mutableStateOf<Picker?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var uncertain by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val enabled = !busy && !uncertain

    BackHandler { if (!busy) onBack() }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(if (pattern == null) "Add pattern" else "Edit pattern") },
                navigationIcon = { TextButton(onClick = onBack, enabled = !busy) { Text("Back") } }
            )
        },
        bottomBar = {
            Surface(shadowElevation = 2.dp) {
                Column(Modifier.navigationBarsPadding().padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)) {
                error?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
                }
                Button(
                    onClick = {
                        if (uncertain) {
                            onBack()
                        } else {
                            val validation = draft.validationError()
                            if (validation != null) {
                                error = validation
                            } else {
                                busy = true
                                error = null
                                val submitted = draft
                                scope.launch {
                                    try {
                                        onSaved(api.save(submitted, pattern?.id))
                                    } catch (e: CancellationException) {
                                        throw e
                                    } catch (e: Exception) {
                                        uncertain = pattern == null && e !is ApiException
                                        error = if (uncertain) "Save could not be confirmed. Check your patterns before trying again."
                                            else e.message ?: "Unable to save pattern."
                                    } finally {
                                        busy = false
                                    }
                                }
                            }
                        }
                    },
                    enabled = !busy,
                    modifier = Modifier.fillMaxWidth()
                ) {
                    Text(if (busy) "Please wait…" else if (uncertain) "Check patterns" else "Save pattern")
                }
                }
            }
        }
    ) { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            OutlinedTextField(
                value = draft.name,
                onValueChange = { draft = draft.copy(name = it); error = null },
                enabled = enabled,
                label = { Text("Pattern name") },
                placeholder = { Text("Job morning") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                FieldLabel("Routes")
                if (draft.routes.isNotEmpty()) {
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        draft.routes.forEach { route ->
                            FilterChip(
                                selected = true,
                                enabled = enabled,
                                onClick = { draft = draft.copy(routes = draft.routes.filterNot { it.id == route.id }) },
                                label = { Text(route.label + if (route.detail == "Unavailable") " (unavailable) ×" else " ×") }
                            )
                        }
                    }
                }
                OutlinedButton(
                    onClick = { picker = Picker.ROUTES },
                    enabled = enabled,
                    modifier = Modifier.fillMaxWidth()
                ) { Text(if (draft.routes.isEmpty()) "Choose routes" else "Change routes") }
            }
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                FieldLabel("Stop")
                draft.stop?.let { stop ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(stop.label, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge)
                        TextButton(onClick = { draft = draft.copy(stop = null) }, enabled = enabled) {
                            Text("Clear")
                        }
                    }
                }
                OutlinedButton(
                    onClick = { picker = Picker.STOP },
                    enabled = enabled,
                    modifier = Modifier.fillMaxWidth()
                ) { Text(if (draft.stop == null) "Choose stop" else "Change stop") }
            }
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                FieldLabel("Weekdays")
                weekdayLabels.chunked(4).forEachIndexed { rowIndex, labels ->
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        labels.forEachIndexed { columnIndex, day ->
                            val number = rowIndex * 4 + columnIndex + 1
                            FilterChip(
                                selected = number in draft.days,
                                enabled = enabled,
                                modifier = Modifier.weight(1f),
                                onClick = {
                                    val days = if (number in draft.days) draft.days - number else draft.days + number
                                    draft = draft.copy(days = days)
                                },
                                label = { Text(day) }
                            )
                        }
                        repeat(4 - labels.size) { Spacer(Modifier.weight(1f)) }
                    }
                }
            }
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                FieldLabel("Time intervals")
                Text("Moscow time", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                draft.intervals.forEachIndexed { index, interval ->
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        TimeButton(interval.start, enabled, Modifier.weight(1f)) { value ->
                            draft = draft.copy(intervals = draft.intervals.mapIndexed { i, it ->
                                if (i == index) it.copy(start = value) else it
                            })
                        }
                        Text("–")
                        TimeButton(interval.end, enabled, Modifier.weight(1f)) { value ->
                            draft = draft.copy(intervals = draft.intervals.mapIndexed { i, it ->
                                if (i == index) it.copy(end = value) else it
                            })
                        }
                        if (draft.intervals.size > 1) {
                            TextButton(
                                onClick = { draft = draft.copy(intervals = draft.intervals.filterIndexed { i, _ -> i != index }) },
                                enabled = enabled
                            ) { Text("Remove") }
                        }
                    }
                }
                TextButton(
                    onClick = { draft = draft.copy(intervals = draft.intervals + TimeInterval("17:00", "18:00")) },
                    enabled = enabled
                ) { Text("+ Add interval") }
            }
            OutlinedTextField(
                value = draft.lead,
                onValueChange = { if (it.length <= 2 && it.all(Char::isDigit)) draft = draft.copy(lead = it) },
                enabled = enabled,
                label = { Text("Notify before (minutes)") },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                FieldLabel("Active", Modifier.weight(1f))
                Switch(checked = draft.active, enabled = enabled, onCheckedChange = { draft = draft.copy(active = it) })
            }
            if (pattern != null) {
                TextButton(onClick = { confirmDelete = true }, enabled = enabled) {
                    Text("Delete pattern", color = MaterialTheme.colorScheme.error)
                }
            }
        }
    }
    when (picker) {
        Picker.ROUTES -> DirectoryPicker(
            title = "Choose routes",
            multiple = true,
            initial = draft.routes,
            load = { q, offset -> api.routes(draft.stop?.id, q, offset) },
            onDismiss = { picker = null },
            onSelected = { draft = draft.copy(routes = it); picker = null }
        )
        Picker.STOP -> DirectoryPicker(
            title = "Choose stop",
            multiple = false,
            initial = listOfNotNull(draft.stop),
            load = { q, offset -> api.stops(draft.routes.map { it.id }, q, offset) },
            onDismiss = { picker = null },
            onSelected = { draft = draft.copy(stop = it.singleOrNull()); picker = null }
        )
        null -> Unit
    }
    if (confirmDelete && pattern != null) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text("Delete pattern?") },
            text = { Text("Scheduled reminders for this pattern will stop.") },
            confirmButton = {
                TextButton(onClick = {
                    confirmDelete = false
                    busy = true
                    scope.launch {
                        try {
                            api.delete(pattern.id)
                            onDeleted(pattern.id)
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            error = e.message ?: "Unable to delete pattern."
                        } finally {
                            busy = false
                        }
                    }
                }) { Text("Delete", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text("Cancel") } }
        )
    }
}

@Composable
private fun FieldLabel(label: String, modifier: Modifier = Modifier) {
    Text(label, style = MaterialTheme.typography.titleMedium, modifier = modifier)
}

@Composable
private fun TimeButton(time: String, enabled: Boolean, modifier: Modifier, onChanged: (String) -> Unit) {
    val context = LocalContext.current
    OutlinedButton(
        enabled = enabled,
        modifier = modifier,
        onClick = {
            val parts = time.split(':')
            TimePickerDialog(context, { _, hour, minute ->
                onChanged(String.format(Locale.ROOT, "%02d:%02d", hour, minute))
            }, parts[0].toInt(), parts[1].toInt(), true).show()
        }
    ) { Text(time) }
}
