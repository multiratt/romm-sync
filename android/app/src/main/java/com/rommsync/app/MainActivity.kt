package com.rommsync.app

import android.content.Context
import android.hardware.input.InputManager
import android.os.Bundle
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.windowInsetsPadding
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
            val dev = InputDevice.getDevice(deviceId)
            vm.logInputEvent("hotplug added id=$deviceId name=\"${dev?.name.orEmpty()}\"")
            vm.refreshControllers()
        }

        override fun onInputDeviceRemoved(deviceId: Int) {
            vm.logInputEvent("hotplug removed id=$deviceId")
            vm.refreshControllers()
        }

        override fun onInputDeviceChanged(deviceId: Int) {
            val dev = InputDevice.getDevice(deviceId) ?: return
            val src = dev.sources
            val isPad = (src and InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD ||
                (src and InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK
            if (isPad && !dev.isVirtual) {
                vm.logInputEvent("hotplug changed id=$deviceId name=\"${dev.name.orEmpty()}\"")
                vm.refreshControllers()
            }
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

                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .background(RommColors.Background)
                        .windowInsetsPadding(WindowInsets.systemBars),
                ) {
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
    }

    private var lastMotionKeyCode: Int = 0

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val ui = vm.state.value
        val capturing = ui.capturingInputAction != null
        val testing = ui.testingControllerInput
        if ((capturing || testing) && event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) {
            val devName = event.device?.name.orEmpty()
            if (GamepadSupport.isIgnoredSystemKey(event.keyCode)) {
                vm.logInputEvent("ignored system key=${event.keyCode} dev=\"$devName\"")
            } else if (vm.handleCapturedKeyEvent(event.keyCode, devName, source = "KeyEvent")) {
                return true
            }
        }
        return super.dispatchKeyEvent(event)
    }

    override fun dispatchGenericMotionEvent(event: MotionEvent): Boolean {
        val ui = vm.state.value
        val capturing = ui.capturingInputAction != null
        val testing = ui.testingControllerInput
        if (capturing || testing) {
            val devName = event.device?.name.orEmpty()
            val axes = intArrayOf(
                MotionEvent.AXIS_LTRIGGER,
                MotionEvent.AXIS_RTRIGGER,
                MotionEvent.AXIS_BRAKE,
                MotionEvent.AXIS_GAS,
                MotionEvent.AXIS_HAT_X,
                MotionEvent.AXIS_HAT_Y,
            )
            var matchedCode: Int? = null
            var matchedAxis = 0
            var matchedVal = 0f
            for (axis in axes) {
                val v = event.getAxisValue(axis)
                val kc = GamepadSupport.axisValueToKeyCode(axis, v)
                if (kc != null) {
                    matchedCode = kc
                    matchedAxis = axis
                    matchedVal = v
                    break
                }
            }
            if (matchedCode != null) {
                if (matchedCode != lastMotionKeyCode) {
                    lastMotionKeyCode = matchedCode
                    val src = "Motion/${GamepadSupport.axisName(matchedAxis)}(${String.format("%.2f", matchedVal)})"
                    if (vm.handleCapturedKeyEvent(matchedCode, devName, source = src)) {
                        return true
                    }
                }
                return true
            } else {
                lastMotionKeyCode = 0
            }
        }
        return super.dispatchGenericMotionEvent(event)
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
