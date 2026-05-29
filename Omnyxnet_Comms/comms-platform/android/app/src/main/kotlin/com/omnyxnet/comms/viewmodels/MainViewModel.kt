// MainViewModel.kt — Main ViewModel (Android Architecture Components)
//
// Single source of truth for all UI state, bridging IPC + services.
// Equivalent of iOS AppState.

package com.omnyxnet.comms.viewmodels

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.omnyxnet.comms.ipc.BackendIPCClient
import com.omnyxnet.comms.models.*
import com.omnyxnet.comms.services.VibeSoundscape
import com.omnyxnet.comms.services.SyncStateMonitor
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import java.time.Instant

class MainViewModel(application: Application) : AndroidViewModel(application) {
    private val ipcClient = BackendIPCClient.getInstance()

    // ── Services ──────────────────────────────────────────────────────────────
    val soundscape    = VibeSoundscape()
    val syncMonitor   = SyncStateMonitor(application)

    // ── UI State ──────────────────────────────────────────────────────────────
    private val _messages      = MutableStateFlow<List<OmnyxMessage>>(emptyList())
    val messages: StateFlow<List<OmnyxMessage>> = _messages.asStateFlow()

    private val _peers         = MutableStateFlow<List<Peer>>(emptyList())
    val peers: StateFlow<List<Peer>> = _peers.asStateFlow()

    private val _vibeMatches   = MutableStateFlow<List<VibeMatch>>(emptyList())
    val vibeMatches: StateFlow<List<VibeMatch>> = _vibeMatches.asStateFlow()

    private val _relics        = MutableStateFlow<List<Relic>>(emptyList())
    val relics: StateFlow<List<Relic>> = _relics.asStateFlow()

    private val _flowState     = MutableStateFlow<FlowState?>(null)
    val flowState: StateFlow<FlowState?> = _flowState.asStateFlow()

    private val _encMode       = MutableStateFlow(EncryptionMode.WARRIOR)
    val encryptionMode: StateFlow<EncryptionMode> = _encMode.asStateFlow()

    private val _blindDatePhase = MutableStateFlow(BlindDatePhase.PHASE1_VIBE_ONLY)
    val blindDatePhase: StateFlow<BlindDatePhase> = _blindDatePhase.asStateFlow()

    private val _sentimentScore = MutableStateFlow(0f)
    val sentimentScore: StateFlow<Float> = _sentimentScore.asStateFlow()

    private val _dreamMapEvents = MutableStateFlow<List<DreamMapEvent>>(emptyList())
    val dreamMapEvents: StateFlow<List<DreamMapEvent>> = _dreamMapEvents.asStateFlow()

    private val _bioVerified    = MutableStateFlow(false)
    val bioVerified: StateFlow<Boolean> = _bioVerified.asStateFlow()

    private val _soundscapeEnabled  = MutableStateFlow(true)
    val soundscapeEnabled: StateFlow<Boolean> = _soundscapeEnabled.asStateFlow()

    private val _digitalTwinEnabled = MutableStateFlow(true)
    val digitalTwinEnabled: StateFlow<Boolean> = _digitalTwinEnabled.asStateFlow()

    private val _gamificationEnabled = MutableStateFlow(true)
    val gamificationEnabled: StateFlow<Boolean> = _gamificationEnabled.asStateFlow()

    // ── Initialise ────────────────────────────────────────────────────────────

    init {
        viewModelScope.launch { loadRelics() }
        // Start soundscape (Requirement 5).
        soundscape.start()
        // Observe SyncStateMonitor for Flow State detection (Requirement 13).
        viewModelScope.launch {
            syncMonitor.latestResult.collect { result ->
                if (result != null && result.isFlowState) {
                    onFlowStateDetected(
                        FlowState(
                            usersInSync  = result.participants,
                            syncLevel    = result.syncLevel,
                            heartRateSync = result.heartRateSync,
                            cadenceSync  = result.cadenceSync
                        )
                    )
                }
            }
        }
    }

    override fun onCleared() {
        super.onCleared()
        soundscape.stop()
        syncMonitor.stop()
    }

    // ── Messages ──────────────────────────────────────────────────────────────

    fun onMessageReceived(message: OmnyxMessage) {
        _messages.value = _messages.value + message
    }

    // ── Dream Map ─────────────────────────────────────────────────────────────

    fun onDreamMapEvent(event: DreamMapEvent, sentiment: Float) {
        _dreamMapEvents.value = _dreamMapEvents.value + event
        _sentimentScore.value = sentiment
        // Update soundscape to match new sentiment (Requirement 5.3).
        if (_soundscapeEnabled.value) {
            soundscape.updateSentiment(sentiment)
        }
    }

    // ── Vibe Nebula ───────────────────────────────────────────────────────────

    fun onVibeMatchesUpdated(matches: List<VibeMatch>) {
        _vibeMatches.value = matches
    }

    // ── Relics ────────────────────────────────────────────────────────────────

    fun loadRelics() {
        viewModelScope.launch {
            _relics.value = ipcClient.listRelics()
        }
    }

    fun onRelicForged(relic: Relic) {
        _relics.value = _relics.value + relic
    }

    // ── Flow State ────────────────────────────────────────────────────────────

    fun onFlowStateDetected(flow: FlowState) {
        _flowState.value = flow
    }

    // ── Encryption ────────────────────────────────────────────────────────────

    fun setEncryptionMode(mode: EncryptionMode) {
        _encMode.value = mode
        viewModelScope.launch {
            ipcClient.setEncryptionMode(mode, "default")
        }
    }

    // ── Blind Date ────────────────────────────────────────────────────────────

    fun advanceBlindDatePhase(dimensionId: String, mutualAgreement: Boolean) {
        if (!mutualAgreement) return
        _blindDatePhase.value = _blindDatePhase.value.next()
    }

    // ── Mutual Burn ───────────────────────────────────────────────────────────

    fun initiateMutualBurn(dimensionId: String) {
        viewModelScope.launch {
            ipcClient.initiateBurn(dimensionId)
        }
    }

    fun confirmMutualBurn(dimensionId: String) {
        viewModelScope.launch {
            ipcClient.confirmBurn(dimensionId)
            // Clear local state for the dimension.
            _messages.value      = _messages.value.filter { it.dimensionId != dimensionId }
            _dreamMapEvents.value = emptyList()
            _vibeMatches.value   = emptyList()
            _flowState.value     = null
            // Purge Ghost Protocol buffers via JNI (Requirement 14.4).
            com.omnyxnet.comms.jni.OmnyxNetJNI.ghostPurgeAll()
        }
    }

    // ── Bio-Signature ─────────────────────────────────────────────────────────

    fun onBioSignatureResult(result: com.omnyxnet.comms.models.BioSignatureResult) {
        _bioVerified.value = result.verified
    }

    // ── Settings ──────────────────────────────────────────────────────────────

    fun setSoundscapeEnabled(enabled: Boolean) {
        _soundscapeEnabled.value = enabled
        if (enabled) {
            soundscape.start()
            soundscape.updateSentiment(_sentimentScore.value)
        } else {
            soundscape.stop()
        }
    }

    fun setDigitalTwinEnabled(enabled: Boolean) { _digitalTwinEnabled.value = enabled }

    fun setGamificationEnabled(enabled: Boolean) { _gamificationEnabled.value = enabled }
}
