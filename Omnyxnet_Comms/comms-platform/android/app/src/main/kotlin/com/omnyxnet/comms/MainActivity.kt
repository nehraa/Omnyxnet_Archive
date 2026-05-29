// MainActivity.kt — Android entry point with Jetpack Compose navigation
package com.omnyxnet.comms

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.omnyxnet.comms.models.*
import com.omnyxnet.comms.services.BioSignatureVerifier
import com.omnyxnet.comms.services.HapticController
import com.omnyxnet.comms.ui.screens.*
import com.omnyxnet.comms.viewmodels.MainViewModel
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val haptic = HapticController(this)
        val bioVerifier = BioSignatureVerifier(this)

        setContent {
            OmnyxNetTheme {
                OmnyxNetApp(haptic = haptic, bioVerifier = bioVerifier)
            }
        }
    }
}

// ── Top-level composable ──────────────────────────────────────────────────────

@Composable
fun OmnyxNetApp(
    haptic: HapticController,
    bioVerifier: BioSignatureVerifier,
    vm: MainViewModel = viewModel()
) {
    val bioVerified by vm.bioVerified.collectAsStateWithLifecycle()
    val scope = rememberCoroutineScope()

    if (!bioVerified) {
        BioVerificationGate(
            onVerify = {
                scope.launch {
                    val result = bioVerifier.verify()
                    vm.onBioSignatureResult(result)
                }
            }
        )
    } else {
        MainNavigation(vm = vm, haptic = haptic)
    }
}

// ── Bio Verification Gate ─────────────────────────────────────────────────────

@Composable
fun BioVerificationGate(onVerify: () -> Unit) {
    var verifying by remember { mutableStateOf(false) }
    var failed    by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier.fillMaxSize().padding(32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center
    ) {
        Icon(Icons.Filled.Face, contentDescription = null,
            modifier = Modifier.size(80.dp), tint = Color(0xFF9C27B0))
        Spacer(Modifier.height(24.dp))
        Text("OmnyxNet", fontSize = 28.sp, fontWeight = FontWeight.Bold)
        Text("Bio-Signature Verification Required",
            fontSize = 14.sp, color = Color.Gray)
        Spacer(Modifier.height(32.dp))
        if (verifying) {
            CircularProgressIndicator(color = Color(0xFF9C27B0))
        } else {
            Button(
                onClick = { verifying = true; failed = false; onVerify() },
                colors = ButtonDefaults.buttonColors(containerColor = Color(0xFF9C27B0))
            ) {
                Text("Begin Verification")
            }
        }
        if (failed) {
            Spacer(Modifier.height(16.dp))
            Text("Verification failed. Please try again.", color = Color.Red)
        }
    }
}

// ── Main Navigation ────────────────────────────────────────────────────────────

@Composable
fun MainNavigation(vm: MainViewModel, haptic: HapticController) {
    var selectedTab by remember { mutableStateOf(0) }

    val sentimentScore  by vm.sentimentScore.collectAsStateWithLifecycle()
    val dreamMapEvents  by vm.dreamMapEvents.collectAsStateWithLifecycle()
    val vibeMatches     by vm.vibeMatches.collectAsStateWithLifecycle()
    val blindDatePhase  by vm.blindDatePhase.collectAsStateWithLifecycle()
    val messages        by vm.messages.collectAsStateWithLifecycle()
    val relics          by vm.relics.collectAsStateWithLifecycle()
    val encMode         by vm.encryptionMode.collectAsStateWithLifecycle()

    Scaffold(
        bottomBar = {
            NavigationBar {
                NavigationBarItem(
                    selected = selectedTab == 0,
                    onClick  = { selectedTab = 0 },
                    icon     = { Icon(Icons.Filled.Star, null) },
                    label    = { Text("Vibe") }
                )
                NavigationBarItem(
                    selected = selectedTab == 1,
                    onClick  = { selectedTab = 1 },
                    icon     = { Icon(Icons.Filled.Place, null) },
                    label    = { Text("Dream Map") }
                )
                NavigationBarItem(
                    selected = selectedTab == 2,
                    onClick  = { selectedTab = 2 },
                    icon     = { Icon(Icons.Filled.Email, null) },
                    label    = { Text("Messages") }
                )
                NavigationBarItem(
                    selected = selectedTab == 3,
                    onClick  = { selectedTab = 3 },
                    icon     = { Icon(Icons.Filled.Lock, null) },
                    label    = { Text("Relics") }
                )
                NavigationBarItem(
                    selected = selectedTab == 4,
                    onClick  = { selectedTab = 4 },
                    icon     = { Icon(Icons.Filled.Settings, null) },
                    label    = { Text("Settings") }
                )
            }
        }
    ) { paddingValues ->
        Box(Modifier.padding(paddingValues)) {
            when (selectedTab) {
                0 -> VibeNebulaScreen(
                        matches       = vibeMatches,
                        currentPhase  = blindDatePhase
                    )
                1 -> DreamMapScreen(
                        sentimentScore = sentimentScore,
                        events         = dreamMapEvents
                    )
                2 -> MessagesScreen(messages = messages)
                3 -> RelicsScreen(relics = relics)
                4 -> SettingsScreen(
                        encryptionMode         = encMode,
                        soundscapeEnabled      = true,
                        digitalTwinEnabled     = true,
                        gamificationEnabled    = true,
                        onEncryptionModeChange = { vm.setEncryptionMode(it) },
                        onSoundscapeChange     = { vm.setSoundscapeEnabled(it) },
                        onDigitalTwinChange    = { vm.setDigitalTwinEnabled(it) },
                        onGamificationChange   = { vm.setGamificationEnabled(it) },
                        onInitiateBurn         = { vm.initiateMutualBurn("default") }
                    )
            }
        }
    }
}

// ── Messages Screen ────────────────────────────────────────────────────────────

@Composable
fun MessagesScreen(messages: List<OmnyxMessage>) {
    if (messages.isEmpty()) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            Text("No messages yet.", color = Color.Gray)
        }
    } else {
        androidx.compose.foundation.lazy.LazyColumn(Modifier.fillMaxSize().padding(8.dp)) {
            items(messages.size) { i ->
                val msg = messages[i]
                Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Column(Modifier.padding(12.dp)) {
                        Text(msg.sender, fontWeight = FontWeight.Bold)
                        Text(String(msg.content, Charsets.UTF_8), color = Color.Gray)
                    }
                }
            }
        }
    }
}

// ── Relics Screen ──────────────────────────────────────────────────────────────

@Composable
fun RelicsScreen(relics: List<Relic>) {
    if (relics.isEmpty()) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            Text("No relics forged yet.", color = Color.Gray)
        }
    } else {
        androidx.compose.foundation.lazy.LazyColumn(Modifier.fillMaxSize().padding(8.dp)) {
            items(relics.size) { i ->
                val relic = relics[i]
                Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Column(Modifier.padding(12.dp)) {
                        Text("Relic ${relic.id.take(8)}…", fontWeight = FontWeight.Bold)
                        Text(relic.createdAt.toString(), color = Color.Gray, fontSize = 12.sp)
                    }
                }
            }
        }
    }
}

// ── Settings Screen ────────────────────────────────────────────────────────────

@Composable
fun SettingsScreen(
    encryptionMode:      EncryptionMode,
    soundscapeEnabled:   Boolean,
    digitalTwinEnabled:  Boolean,
    gamificationEnabled: Boolean,
    onEncryptionModeChange: (EncryptionMode) -> Unit,
    onSoundscapeChange:     (Boolean) -> Unit,
    onDigitalTwinChange:    (Boolean) -> Unit,
    onGamificationChange:   (Boolean) -> Unit,
    onInitiateBurn:         () -> Unit
) {
    Column(Modifier.fillMaxSize().padding(16.dp)) {
        Text("Settings", fontWeight = FontWeight.Bold, fontSize = 22.sp)
        Spacer(Modifier.height(16.dp))

        Text("Encryption Mode", fontWeight = FontWeight.SemiBold)
        Row {
            EncryptionMode.values().forEach { mode ->
                FilterChip(
                    selected = encryptionMode == mode,
                    onClick  = { onEncryptionModeChange(mode) },
                    label    = { Text(mode.name) },
                    modifier = Modifier.padding(end = 8.dp)
                )
            }
        }

        Spacer(Modifier.height(16.dp))
        Text("AI Features", fontWeight = FontWeight.SemiBold)
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Vibe Soundscape", Modifier.weight(1f))
            Switch(soundscapeEnabled, onSoundscapeChange)
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Digital Twin Proxy", Modifier.weight(1f))
            Switch(digitalTwinEnabled, onDigitalTwinChange)
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Dream Map Gamification", Modifier.weight(1f))
            Switch(gamificationEnabled, onGamificationChange)
        }

        Spacer(Modifier.height(16.dp))
        Button(
            onClick = onInitiateBurn,
            colors = ButtonDefaults.buttonColors(containerColor = Color.Red)
        ) {
            Text("Initiate Mutual Burn")
        }
    }
}

// ── Theme ────────────────────────────────────────────────────────────────────

@Composable
fun OmnyxNetTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            primary   = Color(0xFF9C27B0),
            secondary = Color(0xFF7B1FA2),
            background = Color(0xFF0A0A0F)
        ),
        content = content
    )
}
