package com.rommsync.app.ui.screens

import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.vectorResource
import com.rommsync.app.R

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.rommsync.app.ui.components.QrScannerDialog
import com.rommsync.app.ui.theme.RommColors

@Composable
fun LoginScreen(
    initialServerUrl: String,
    errorMessage: String?,
    busyMessage: String?,
    onLoginPassword: (url: String, user: String, pass: String, insecure: Boolean) -> Unit,
    onLoginToken: (url: String, token: String, insecure: Boolean) -> Unit,
    onQrResult: (String) -> Unit,
) {
    var modeTab by rememberSaveable { mutableIntStateOf(0) }
    var serverUrl by rememberSaveable { mutableStateOf(initialServerUrl.ifBlank { "https://" }) }
    var username by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var token by rememberSaveable { mutableStateOf("") }
    var insecure by rememberSaveable { mutableStateOf(false) }
    var showQr by rememberSaveable { mutableStateOf(false) }

    if (showQr) {
        QrScannerDialog(
            onResult = {
                showQr = false
                onQrResult(it)
            },
            onDismiss = { showQr = false },
        )
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(RommColors.Background)
            .verticalScroll(rememberScrollState())
            .padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Card(
            colors = CardDefaults.cardColors(containerColor = RommColors.Surface),
            modifier = Modifier.widthIn(max = 520.dp).fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier.padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text("RomM-Sync", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold, color = RommColors.TextPrimary)
                Text("Connect your RomM server to play and sync saves across ROCKNIX and Android.", color = RommColors.TextMuted)

                TabRow(selectedTabIndex = modeTab, containerColor = RommColors.SurfaceVariant) {
                    Tab(selected = modeTab == 0, onClick = { modeTab = 0 }, text = { Text("Account") })
                    Tab(selected = modeTab == 1, onClick = { modeTab = 1 }, text = { Text("API Token") })
                }

                OutlinedTextField(
                    value = serverUrl,
                    onValueChange = { serverUrl = it },
                    label = { Text("Server URL") },
                    placeholder = { Text("https://romm.example.com") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )

                if (modeTab == 0) {
                    OutlinedTextField(
                        value = username,
                        onValueChange = { username = it },
                        label = { Text("Username") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = password,
                        onValueChange = { password = it },
                        label = { Text("Password") },
                        visualTransformation = PasswordVisualTransformation(),
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                } else {
                    OutlinedTextField(
                        value = token,
                        onValueChange = { token = it },
                        label = { Text("Bearer Token") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = insecure, onCheckedChange = { insecure = it })
                    Text("Allow self-signed HTTPS certificates", color = RommColors.TextMuted)
                }

                if (!errorMessage.isNullOrBlank()) {
                    Text(errorMessage, color = RommColors.BadgeConflict, style = MaterialTheme.typography.bodySmall)
                }

                Button(
                    onClick = {
                        if (modeTab == 0) onLoginPassword(serverUrl, username, password, insecure)
                        else onLoginToken(serverUrl, token, insecure)
                    },
                    enabled = busyMessage == null,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text(busyMessage ?: "Sign In")
                }

                OutlinedButton(
                    onClick = { showQr = true },
                    enabled = busyMessage == null,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 46.dp),
                ) {
                    Icon(ImageVector.vectorResource(R.drawable.ic_qr_code_scanner), contentDescription = null)
                    Spacer(Modifier.width(8.dp))
                    Text("Scan Setup QR Code")
                }
            }
        }
    }
}
