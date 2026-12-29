package com.rommsync.app.platform

import android.view.KeyEvent

/**
 * Normalizes external gamepad / D-pad actions and enforces ROCKNIX v0.3.6 non-wrapping
 * list bounds across Android screens.
 */
object GamepadSupport {
    fun clampIndex(current: Int, delta: Int, size: Int): Int {
        if (size <= 0) return 0
        return (current + delta).coerceIn(0, size - 1)
    }

    fun isConfirmKey(keyCode: Int, buttonLayout: String): Boolean {
        return when (buttonLayout.lowercase()) {
            "nintendo" -> keyCode == KeyEvent.KEYCODE_BUTTON_B || keyCode == KeyEvent.KEYCODE_DPAD_CENTER || keyCode == KeyEvent.KEYCODE_ENTER
            else -> keyCode == KeyEvent.KEYCODE_BUTTON_A || keyCode == KeyEvent.KEYCODE_DPAD_CENTER || keyCode == KeyEvent.KEYCODE_ENTER
        }
    }

    fun isBackKey(keyCode: Int, buttonLayout: String): Boolean {
        return when (buttonLayout.lowercase()) {
            "nintendo" -> keyCode == KeyEvent.KEYCODE_BUTTON_A || keyCode == KeyEvent.KEYCODE_BACK
            else -> keyCode == KeyEvent.KEYCODE_BUTTON_B || keyCode == KeyEvent.KEYCODE_BACK
        }
    }
}
