package com.rommsync.app.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.rommsync.app.data.SyncConflictDTO
import com.rommsync.app.ui.components.ConfirmDialog
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.formatBytes
import com.rommsync.app.ui.components.formatTimestamp
import com.rommsync.app.ui.theme.RommColors

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ConflictResolverScreen(
    conflicts: List<SyncConflictDTO>,
    onBack: () -> Unit,
    onResolve: (SyncConflictDTO, String) -> Unit,
) {
    var pendingAction by remember { mutableStateOf<Triple<SyncConflictDTO, String, String>?>(null) }

    pendingAction?.let { (c, choice, desc) ->
        ConfirmDialog(
            title = "Confirm Resolution",
            message = desc,
            confirmText = "Apply",
            destructive = choice == "remove" || choice == "delete_local" || choice == "delete_server",
            onConfirm = {
                pendingAction = null
                onResolve(c, choice)
            },
            onDismiss = { pendingAction = null },
        )
    }

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back", tint = RommColors.TextPrimary)
            }
            Text("Resolve Conflicts (${conflicts.size})", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold, color = RommColors.TextPrimary)
        }
        if (conflicts.isEmpty()) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Text("No sync conflicts.", color = RommColors.TextMuted)
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(conflicts) { c ->
                    Card(modifier = Modifier.fillMaxWidth(), colors = CardDefaults.cardColors(containerColor = RommColors.Surface)) {
                        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            FlowRow(
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                SyncBadgePill("CONFLICT")
                                SyncBadgePill(c.kind.uppercase())
                                Text(c.romName, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold)
                            }
                            Text(
                                "Local: ${formatTimestamp(c.localModTimeMs)} · ${formatBytes(c.localSize)} · ${c.localCore.ifBlank { "?" }}",
                                color = RommColors.TextMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            Text(
                                "Server: ${formatTimestamp(c.serverModTimeMs)} · ${formatBytes(c.serverSize)} · ${c.serverDevice.ifBlank { "Server" }}",
                                color = RommColors.TextMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                Button(
                                    onClick = { pendingAction = Triple(c, "keep_local", "Replace server version of \"${c.romName}\" with your local file?") },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                    modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                ) { Text("Use Local", maxLines = 2, textAlign = TextAlign.Center) }
                                Button(
                                    onClick = { pendingAction = Triple(c, "use_server", "Replace your local file of \"${c.romName}\" with the server version?") },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                    modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                ) { Text("Use Server", maxLines = 2, textAlign = TextAlign.Center) }
                            }
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                OutlinedButton(
                                    onClick = { pendingAction = Triple(c, "new_slot", "Keep both versions of \"${c.romName}\" by saving local into a new slot?") },
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                    modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                ) { Text("New Slot", maxLines = 2, textAlign = TextAlign.Center) }
                                OutlinedButton(
                                    onClick = { pendingAction = Triple(c, "remove", "Dismiss/remove conflict entry for \"${c.romName}\" without changing files?") },
                                    colors = ButtonDefaults.outlinedButtonColors(contentColor = RommColors.BadgeConflict),
                                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                    modifier = Modifier.weight(1f).heightIn(min = 44.dp),
                                ) { Text("Dismiss", maxLines = 2, textAlign = TextAlign.Center) }
                            }
                        }
                    }
                }
            }
        }
    }
}
