package com.rommsync.app

import android.content.Context
import android.hardware.input.InputManager
import android.os.Bundle
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.windowsizeclass.ExperimentalMaterial3WindowSizeClassApi
import androidx.compose.material3.windowsizeclass.WindowWidthSizeClass
import androidx.compose.material3.windowsizeclass.calculateWindowSizeClass
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import com.rommsync.app.platform.GamepadSupport
import com.rommsync.app.ui.screens.AdaptiveAppShell
import com.rommsync.app.ui.screens.LoginScreen
import com.rommsync.app.ui.screens.PermissionScreen
import com.rommsync.app.ui.theme.RommColors
import com.rommsync.app.ui.theme.RommSyncTheme
import com.rommsync.app.viewmodel.MainViewModel

class MainActivity : ComponentActivity() {
    private val vm: MainViewModel by viewModels()
    private var inputManager: InputManager? = null

    private val inputDeviceListener = object : InputManager.InputDeviceListener {
        override fun onInputDeviceAdded(deviceId: Int) {
            vm.refreshControllers()
        }

        override fun onInputDeviceRemoved(deviceId: Int) {
            vm.refreshControllers()
        }

        override fun onInputDeviceChanged(deviceId: Int) {
            vm.refreshControllers()
        }
    }

    @OptIn(ExperimentalMaterial3WindowSizeClassApi::class)
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        inputManager = getSystemService(Context.INPUT_SERVICE) as? InputManager
        enableEdgeToEdge()
        setContent {
            RommSyncTheme {
                val ui by vm.state.collectAsState()
                val sizeClass = calculateWindowSizeClass(this)
                val isWide = sizeClass.widthSizeClass != WindowWidthSizeClass.Compact

                when {
                    !ui.initialized -> {
                        Box(
                            modifier = Modifier.fillMaxSize().background(RommColors.Background),
                            contentAlignment = Alignment.Center,
                        ) {
                            CircularProgressIndicator(color = RommColors.Primary)
                        }
                    }
                    !ui.hasStoragePermission -> {
                        PermissionScreen(
                            installedRetroArch = ui.installedRetroArch,
                            onContinueWithoutPermission = { vm.refreshPermissionsAndInit() },
                        )
                    }
                    !ui.config.isConfigured -> {
                        LoginScreen(
                            initialServerUrl = ui.config.serverUrl,
                            errorMessage = ui.loginError,
                            busyMessage = ui.busyMessage,
                            onLoginPassword = { url, user, pass, insecure -> vm.loginPassword(url, user, pass, insecure) },
                            onLoginToken = { url, token, insecure -> vm.loginToken(url, token, insecure) },
                            onQrResult = { vm.applyQrSetup(it) },
                        )
                    }
                    else -> {
                        AdaptiveAppShell(
                            ui = ui,
                            vm = vm,
                            isWideWidth = isWide,
                            onExitApp = { finish() },
                        )
                    }
                }
            }
        }
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val ui = vm.state.value
        val capturing = ui.capturingInputAction != null
        val testing = ui.testingControllerInput
        if ((capturing || testing) && event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) {
            if (!GamepadSupport.isIgnoredSystemKey(event.keyCode)) {
                val devName = event.device?.name.orEmpty()
                if (vm.handleCapturedKeyEvent(event.keyCode, devName)) {
                    return true
                }
            }
        }
        return super.dispatchKeyEvent(event)
    }

    override fun onPause() {
        inputManager?.unregisterInputDeviceListener(inputDeviceListener)
        vm.onHostPaused()
        super.onPause()
    }

    override fun onResume() {
        super.onResume()
        inputManager?.registerInputDeviceListener(inputDeviceListener, null)
        vm.refreshControllers()
        vm.refreshPermissionsAndInit()
        vm.onHostResumed()
    }
}
