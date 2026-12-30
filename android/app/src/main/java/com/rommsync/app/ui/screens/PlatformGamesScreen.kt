package com.rommsync.app.ui.screens

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.rommsync.app.data.PlatformDTO
import com.rommsync.app.data.RomSummaryDTO
import com.rommsync.app.ui.components.CoverImage
import com.rommsync.app.ui.components.PlatformBadgePill
import com.rommsync.app.ui.components.SyncBadgePill
import com.rommsync.app.ui.components.formatBytes
import com.rommsync.app.ui.theme.RommColors

@Composable
fun PlatformGamesScreen(
    platform: PlatformDTO,
    roms: List<RomSummaryDTO>,
    isLandscape: Boolean,
    onBack: () -> Unit,
    onOpenGame: (Int) -> Unit,
) {
    var filter by remember { mutableStateOf("") }
    var showFilter by remember { mutableStateOf(false) }
    var selected by remember(roms) { mutableStateOf(roms.firstOrNull()) }
    val filtered = remember(roms, filter) {
        if (filter.isBlank()) roms else roms.filter { it.name.contains(filter, ignoreCase = true) }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back", tint = RommColors.TextPrimary)
            }
            Text(
                platform.name,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
                color = RommColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(8.dp))
            Text("${filtered.size} ROMs", color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall, maxLines = 1, softWrap = false)
            Spacer(Modifier.width(8.dp))
            OutlinedButton(
                onClick = { showFilter = !showFilter },
                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                modifier = Modifier.heightIn(min = 34.dp),
            ) {
                Icon(ImageVector.vectorResource(R.drawable.ic_filter_list), contentDescription = "Filter", modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(4.dp))
                Text(if (filter.isNotBlank()) "Filter •" else "Filter", style = MaterialTheme.typography.labelSmall, maxLines = 1, softWrap = false)
            }
        }
        if (showFilter || filter.isNotBlank()) {
            OutlinedTextField(
                value = filter,
                onValueChange = { filter = it },
                placeholder = { Text("Filter in ${platform.name}...") },
                singleLine = true,
                trailingIcon = {
                    IconButton(onClick = {
                        filter = ""
                        showFilter = false
                    }) {
                        Icon(Icons.Default.Close, contentDescription = "Close filter")
                    }
                },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            )
        }
        if (isLandscape && filtered.isNotEmpty()) {
            Row(modifier = Modifier.fillMaxSize().padding(top = 6.dp)) {
                LazyColumn(
                    modifier = Modifier.weight(0.58f).fillMaxHeight(),
                    contentPadding = PaddingValues(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(filtered, key = { it.id }) { rom ->
                        RomListRow(
                            rom = rom,
                            highlighted = selected?.id == rom.id,
                            showPlatform = false,
                            onClick = {
                                if (selected?.id == rom.id) onOpenGame(rom.id) else selected = rom
                            },
                        )
                    }
                }
                val preview = selected ?: filtered.first()
                Column(
                    modifier = Modifier.weight(0.42f).fillMaxHeight().verticalScroll(rememberScrollState()).padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    CoverImage(
                        localPath = preview.localCover,
                        remoteUrl = preview.coverUrl,
                        contentDescription = preview.name,
                        modifier = Modifier.fillMaxWidth().height(210.dp).clip(RoundedCornerShape(14.dp)),
                    )
                    Text(preview.name, color = RommColors.TextPrimary, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(formatBytes(preview.fsSizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.bodySmall)
                    Button(
                        onClick = { onOpenGame(preview.id) },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp),
                    ) {
                        Text(if (preview.downloaded) "Open / Play" else "Open / Download")
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(filtered, key = { it.id }) { rom ->
                    RomListRow(rom = rom, highlighted = false, showPlatform = false, onClick = { onOpenGame(rom.id) })
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun RomListRow(
    rom: RomSummaryDTO,
    highlighted: Boolean,
    showPlatform: Boolean,
    onClick: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick),
        colors = CardDefaults.cardColors(containerColor = if (highlighted) RommColors.SurfaceVariant else RommColors.Surface),
        border = BorderStroke(1.dp, if (highlighted) RommColors.Primary else RommColors.Border),
        shape = RoundedCornerShape(12.dp),
    ) {
        Row(
            modifier = Modifier.padding(10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CoverImage(
                localPath = rom.localCover,
                remoteUrl = rom.coverUrl,
                contentDescription = rom.name,
                modifier = Modifier.size(58.dp).clip(RoundedCornerShape(8.dp)),
            )
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(rom.name, color = RommColors.TextPrimary, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                    itemVerticalAlignment = Alignment.CenterVertically,
                ) {
                    if (showPlatform) {
                        PlatformBadgePill(rom.platformName.ifBlank { rom.platformSlug }.uppercase(), platformDir = rom.platformDir, platformSlug = rom.platformSlug, platformName = rom.platformName)
                    }
                    if (rom.downloaded) {
                        SyncBadgePill("LOCAL")
                    }
                    if (rom.saveBadge.isNotBlank()) SyncBadgePill(rom.saveBadge)
                    if (rom.stateBadge.isNotBlank()) SyncBadgePill(rom.stateBadge)
                    Text(formatBytes(rom.fsSizeBytes), color = RommColors.TextMuted, style = MaterialTheme.typography.labelSmall)
                }
            }
        }
    }
}
