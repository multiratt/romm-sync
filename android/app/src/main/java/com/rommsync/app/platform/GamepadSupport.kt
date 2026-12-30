package com.rommsync.app.platform

import android.os.Build
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

@Serializable
data class ConnectedController(
    val deviceId: Int,
    val name: String,
    val descriptor: String = "",
    val vendorId: Int = 0,
    val productId: Int = 0,
    val isExternal: Boolean = false,
) {
    val vidPidHex: String
        get() = if (vendorId > 0 || productId > 0) {
            "%04x:%04x".format(vendorId and 0xffff, productId and 0xffff)
        } else {
            ""
        }
}

@Serializable
data class AndroidInputProfile(
    val buttonLayout: String = "auto", // "auto" | "xbox" | "nintendo"
    val dpadMode: String = "hat", // "hat" | "keys" | "analog_left"
    val overrideInGame: Boolean = false,
    val navMap: Map<String, Int> = emptyMap(), // action key -> KeyEvent.KEYCODE_* (-1 = cleared)
    val navSources: Map<String, String> = emptyMap(), // action key -> "KeyEvent" | "Motion/LTRIGGER" | ...
)

data class NavActionSpec(
    val key: String,
    val label: String,
)

/**
 * Normalizes external gamepad / D-pad actions, per-controller input profiles,
 * clear-first duplicate checking, and ROCKNIX non-wrapping list bounds.
 */
object GamepadSupport {
    const val CLEARED_KEYCODE = -1
    const val DEFAULT_PROFILE_KEY = "default"

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

    val navActionSpecs: List<NavActionSpec> = listOf(
        NavActionSpec("confirm", "Confirm (A)"),
        NavActionSpec("back", "Back (B)"),
        NavActionSpec("x", "Sync / X"),
        NavActionSpec("y", "Filter / Y"),
        NavActionSpec("l1", "L1 (Prev Tab)"),
        NavActionSpec("r1", "R1 (Next Tab)"),
        NavActionSpec("l2", "L2 Trigger"),
        NavActionSpec("r2", "R2 Trigger"),
        NavActionSpec("l3", "L3 Stick Click"),
        NavActionSpec("r3", "R3 Stick Click"),
        NavActionSpec("start", "Start"),
        NavActionSpec("select", "Select"),
        NavActionSpec("guide", "Guide / Menu"),
        NavActionSpec("up", "D-Pad Up"),
        NavActionSpec("down", "D-Pad Down"),
        NavActionSpec("left", "D-Pad Left"),
        NavActionSpec("right", "D-Pad Right"),
    )

    fun clampIndex(current: Int, delta: Int, size: Int): Int {
        if (size <= 0) return 0
        return (current + delta).coerceIn(0, size - 1)
    }

    fun detectConnectedControllers(): List<ConnectedController> {
        val result = mutableListOf<ConnectedController>()
        val seen = mutableSetOf<String>()
        for (id in InputDevice.getDeviceIds()) {
            val dev = InputDevice.getDevice(id) ?: continue
            if (dev.isVirtual) continue
            val sources = dev.sources
            val isGamepad = (sources and InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD ||
                (sources and InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK
            if (!isGamepad) continue
            val name = dev.name.orEmpty().trim()
            if (name.isEmpty()) continue
            val lower = name.lowercase()
            if (lower.contains("sensor") || lower.contains("accelerometer") || lower.contains("touch")) continue
            val external = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                dev.isExternal
            } else {
                !lower.contains("gpio") && !lower.contains("built-in")
            }
            val key = "${dev.descriptor}|$name"
            if (!seen.add(key)) continue
            result += ConnectedController(
                deviceId = id,
                name = name,
                descriptor = dev.descriptor.orEmpty(),
                vendorId = dev.vendorId,
                productId = dev.productId,
                isExternal = external,
            )
        }
        // Prefer external controllers first for profile visibility while preserving order.
        return result.sortedByDescending { it.isExternal }
    }

    fun effectiveProfileKey(
        activeMode: String,
        profiles: Map<String, AndroidInputProfile>,
        connected: List<ConnectedController>,
    ): String {
        val mode = activeMode.trim()
        if (mode.isNotEmpty() && mode != "auto" && profiles.containsKey(mode)) {
            return mode
        }
        val externalFirst = connected.filter { it.isExternal } + connected.filterNot { it.isExternal }
        for (c in externalFirst) {
            if (profiles.containsKey(c.name)) {
                return c.name
            }
        }
        return DEFAULT_PROFILE_KEY
    }

    fun resolvedLayout(
        profile: AndroidInputProfile,
        connected: List<ConnectedController>,
        fallbackLayout: String = "auto",
    ): String {
        val raw = profile.buttonLayout.lowercase().trim().ifEmpty { fallbackLayout.lowercase().trim() }
        return when (raw) {
            "nintendo" -> "nintendo"
            "xbox" -> "xbox"
            else -> {
                // External Xbox/PlayStation controllers always default to Xbox positional layout.
                if (connected.any { it.isExternal }) {
                    "xbox"
                } else {
                    "xbox"
                }
            }
        }
    }

    fun defaultKeyCodeForAction(actionKey: String, layout: String): Int {
        val nintendo = layout.equals("nintendo", ignoreCase = true)
        return when (actionKey.lowercase().trim()) {
            "confirm" -> if (nintendo) KeyEvent.KEYCODE_BUTTON_B else KeyEvent.KEYCODE_BUTTON_A
            "back" -> if (nintendo) KeyEvent.KEYCODE_BUTTON_A else KeyEvent.KEYCODE_BUTTON_B
            "x" -> KeyEvent.KEYCODE_BUTTON_X
            "y" -> KeyEvent.KEYCODE_BUTTON_Y
            "l1" -> KeyEvent.KEYCODE_BUTTON_L1
            "r1" -> KeyEvent.KEYCODE_BUTTON_R1
            "l2" -> KeyEvent.KEYCODE_BUTTON_L2
            "r2" -> KeyEvent.KEYCODE_BUTTON_R2
            "l3" -> KeyEvent.KEYCODE_BUTTON_THUMBL
            "r3" -> KeyEvent.KEYCODE_BUTTON_THUMBR
            "start" -> KeyEvent.KEYCODE_BUTTON_START
            "select" -> KeyEvent.KEYCODE_BUTTON_SELECT
            "guide" -> KeyEvent.KEYCODE_BUTTON_MODE
            "up" -> KeyEvent.KEYCODE_DPAD_UP
            "down" -> KeyEvent.KEYCODE_DPAD_DOWN
            "left" -> KeyEvent.KEYCODE_DPAD_LEFT
            "right" -> KeyEvent.KEYCODE_DPAD_RIGHT
            else -> CLEARED_KEYCODE
        }
    }

    fun effectiveKeyCodeForAction(profile: AndroidInputProfile, actionKey: String, layout: String): Int {
        val bound = profile.navMap[actionKey]
        if (bound != null) {
            return bound
        }
        return defaultKeyCodeForAction(actionKey, layout)
    }

    fun findNavConflict(
        profile: AndroidInputProfile,
        targetAction: String,
        keyCode: Int,
        layout: String,
    ): String? {
        if (keyCode <= 0) return null
        for (spec in navActionSpecs) {
            if (spec.key == targetAction) continue
            if (effectiveKeyCodeForAction(profile, spec.key, layout) == keyCode) {
                return spec.key
            }
        }
        return null
    }

    fun actionForKeyCode(keyCode: Int, profile: AndroidInputProfile, layout: String): String? {
        for (spec in navActionSpecs) {
            if (spec.key == "up" || spec.key == "down" || spec.key == "left" || spec.key == "right") continue
            val code = effectiveKeyCodeForAction(profile, spec.key, layout)
            if (code > 0 && code == keyCode) {
                return spec.key
            }
        }
        return null
    }

    fun isIgnoredSystemKey(keyCode: Int): Boolean {
        return when (keyCode) {
            KeyEvent.KEYCODE_VOLUME_UP,
            KeyEvent.KEYCODE_VOLUME_DOWN,
            KeyEvent.KEYCODE_VOLUME_MUTE,
            KeyEvent.KEYCODE_POWER,
            KeyEvent.KEYCODE_HOME,
            KeyEvent.KEYCODE_APP_SWITCH,
            -> true
            else -> false
        }
    }

    fun keyCodeLabel(keyCode: Int): String {
        return when (keyCode) {
            CLEARED_KEYCODE, 0 -> "Cleared"
            KeyEvent.KEYCODE_BUTTON_A -> "A / South"
            KeyEvent.KEYCODE_BUTTON_B -> "B / East"
            KeyEvent.KEYCODE_BUTTON_X -> "X / West"
            KeyEvent.KEYCODE_BUTTON_Y -> "Y / North"
            KeyEvent.KEYCODE_BUTTON_L1 -> "L1 / LB"
            KeyEvent.KEYCODE_BUTTON_R1 -> "R1 / RB"
            KeyEvent.KEYCODE_BUTTON_L2 -> "L2 / LT"
            KeyEvent.KEYCODE_BUTTON_R2 -> "R2 / RT"
            KeyEvent.KEYCODE_BUTTON_THUMBL -> "L3"
            KeyEvent.KEYCODE_BUTTON_THUMBR -> "R3"
            KeyEvent.KEYCODE_BUTTON_START -> "Start / Menu"
            KeyEvent.KEYCODE_BUTTON_SELECT -> "Select / View"
            KeyEvent.KEYCODE_BUTTON_MODE -> "Guide / Mode"
            KeyEvent.KEYCODE_DPAD_UP -> "D-Pad Up"
            KeyEvent.KEYCODE_DPAD_DOWN -> "D-Pad Down"
            KeyEvent.KEYCODE_DPAD_LEFT -> "D-Pad Left"
            KeyEvent.KEYCODE_DPAD_RIGHT -> "D-Pad Right"
            KeyEvent.KEYCODE_DPAD_CENTER -> "D-Pad Center"
            KeyEvent.KEYCODE_ENTER -> "Enter"
            KeyEvent.KEYCODE_BACK -> "Back"
            else -> "Key #$keyCode"
        }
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

    fun describeController(c: ConnectedController): String {
        val vp = c.vidPidHex.ifBlank { "n/a" }
        return "\"${c.name}\" vidpid=$vp id=${c.deviceId} ext=${c.isExternal}"
    }

    // Maps analog trigger & hat MotionEvent axes to Android KeyEvent codes for Bind / Test Input.
    fun axisValueToKeyCode(axis: Int, value: Float, threshold: Float = 0.5f): Int? {
        return when (axis) {
            MotionEvent.AXIS_LTRIGGER, MotionEvent.AXIS_BRAKE ->
                if (value >= threshold) KeyEvent.KEYCODE_BUTTON_L2 else null
            MotionEvent.AXIS_RTRIGGER, MotionEvent.AXIS_GAS ->
                if (value >= threshold) KeyEvent.KEYCODE_BUTTON_R2 else null
            MotionEvent.AXIS_HAT_X -> when {
                value <= -threshold -> KeyEvent.KEYCODE_DPAD_LEFT
                value >= threshold -> KeyEvent.KEYCODE_DPAD_RIGHT
                else -> null
            }
            MotionEvent.AXIS_HAT_Y -> when {
                value <= -threshold -> KeyEvent.KEYCODE_DPAD_UP
                value >= threshold -> KeyEvent.KEYCODE_DPAD_DOWN
                else -> null
            }
            else -> null
        }
    }

    fun axisName(axis: Int): String = when (axis) {
        MotionEvent.AXIS_LTRIGGER -> "LTRIGGER"
        MotionEvent.AXIS_RTRIGGER -> "RTRIGGER"
        MotionEvent.AXIS_BRAKE -> "BRAKE"
        MotionEvent.AXIS_GAS -> "GAS"
        MotionEvent.AXIS_HAT_X -> "HAT_X"
        MotionEvent.AXIS_HAT_Y -> "HAT_Y"
        else -> "AXIS_$axis"
    }

    // Builds RetroArch Android input_player1_* lines verified against RetroArch's
    // input/drivers/android_input.c axis indices (0=X,1=Y,2=Z,3=RZ,4=HAT_X,5=HAT_Y,6=LTRIGGER,7=RTRIGGER,8=BRAKE,9=GAS)
    // and RetroPad positional mapping (b=South, a=East, y=West, x=North).
    fun buildRetroArchAndroidInputLines(profile: AndroidInputProfile, layout: String): String {
        if (!profile.overrideInGame) return ""
        val btnMapping = listOf(
            "input_player1_b_btn" to "confirm",
            "input_player1_a_btn" to "back",
            "input_player1_y_btn" to "x",
            "input_player1_x_btn" to "y",
            "input_player1_l_btn" to "l1",
            "input_player1_r_btn" to "r1",
            "input_player1_l3_btn" to "l3",
            "input_player1_r3_btn" to "r3",
            "input_player1_start_btn" to "start",
            "input_player1_select_btn" to "select",
        )
        val out = mutableListOf(
            "input_autodetect_enable = \"false\"",
            "input_player1_joypad_index = \"0\"",
        )
        for ((raKey, actionKey) in btnMapping) {
            val code = effectiveKeyCodeForAction(profile, actionKey, layout)
            val valStr = if (code > 0) code.toString() else "nul"
            out += "$raKey = \"$valStr\""
        }

        fun emitTrigger(slot: String, actionKey: String, defaultAxis: String, altAxis: String, altPrefix: String) {
            val code = effectiveKeyCodeForAction(profile, actionKey, layout)
            val src = profile.navSources[actionKey].orEmpty()
            when {
                code == CLEARED_KEYCODE -> {
                    out += "input_player1_${slot}_btn = \"nul\""
                    out += "input_player1_${slot}_axis = \"nul\""
                }
                src.startsWith(altPrefix) -> {
                    out += "input_player1_${slot}_btn = \"nul\""
                    out += "input_player1_${slot}_axis = \"$altAxis\""
                }
                src.startsWith("Motion/") -> {
                    out += "input_player1_${slot}_btn = \"nul\""
                    out += "input_player1_${slot}_axis = \"$defaultAxis\""
                }
                src == "KeyEvent" && code > 0 -> {
                    // Explicit digital trigger (e.g. Switch Pro, 8BitDo Switch/DInput, generic HID).
                    out += "input_player1_${slot}_btn = \"$code\""
                    out += "input_player1_${slot}_axis = \"nul\""
                }
                else -> {
                    // Unknown/default source: dual-mode works for both digital and analog triggers.
                    out += "input_player1_${slot}_btn = \"${if (code > 0) code.toString() else "nul"}\""
                    out += "input_player1_${slot}_axis = \"$defaultAxis\""
                }
            }
        }
        emitTrigger("l2", "l2", "+6", "+8", "Motion/BRAKE")
        emitTrigger("r2", "r2", "+7", "+9", "Motion/GAS")

        val guideCode = effectiveKeyCodeForAction(profile, "guide", layout)
        if (guideCode > 0) {
            out += "input_menu_toggle_btn = \"$guideCode\""
        }

        // Source-driven D-Pad: auto-selects Hat (h0*) vs KeyEvent (19-22) from captured bind source,
        // falling back to legacy profile.dpadMode when unbound.
        val legacyKeys = profile.dpadMode.equals("keys", ignoreCase = true)
        fun emitDpad(dir: String, fallbackKey: Int) {
            val code = effectiveKeyCodeForAction(profile, dir, layout)
            if (code == CLEARED_KEYCODE) {
                out += "input_player1_${dir}_btn = \"nul\""
                return
            }
            val src = profile.navSources[dir].orEmpty()
            when {
                src.startsWith("Motion/HAT") -> out += "input_player1_${dir}_btn = \"h0$dir\""
                src == "KeyEvent" -> out += "input_player1_${dir}_btn = \"$code\""
                legacyKeys -> out += "input_player1_${dir}_btn = \"$fallbackKey\""
                else -> out += "input_player1_${dir}_btn = \"h0$dir\""
            }
        }
        emitDpad("up", KeyEvent.KEYCODE_DPAD_UP)
        emitDpad("down", KeyEvent.KEYCODE_DPAD_DOWN)
        emitDpad("left", KeyEvent.KEYCODE_DPAD_LEFT)
        emitDpad("right", KeyEvent.KEYCODE_DPAD_RIGHT)
        if (profile.dpadMode.equals("analog_left", ignoreCase = true)) {
            out += "input_player1_analog_dpad_mode = \"1\""
        }
        out += "input_player1_l_x_plus_axis = \"+0\""
        out += "input_player1_l_x_minus_axis = \"-0\""
        out += "input_player1_l_y_plus_axis = \"+1\""
        out += "input_player1_l_y_minus_axis = \"-1\""
        out += "input_player1_r_x_plus_axis = \"+2\""
        out += "input_player1_r_x_minus_axis = \"-2\""
        out += "input_player1_r_y_plus_axis = \"+3\""
        out += "input_player1_r_y_minus_axis = \"-3\""
        return out.joinToString("\n")
    }

    fun summarizeOverrides(profile: AndroidInputProfile, layout: String): String {
        if (!profile.overrideInGame) return "autoconfig"
        val map = mutableMapOf<String, String>()
        for (ln in buildRetroArchAndroidInputLines(profile, layout).lines()) {
            val eq = ln.indexOf('=')
            if (eq > 0) {
                map[ln.substring(0, eq).trim()] = ln.substring(eq + 1).trim().trim('"')
            }
        }
        fun trig(slot: String): String {
            val b = map["input_player1_${slot}_btn"].orEmpty()
            val a = map["input_player1_${slot}_axis"].orEmpty()
            return listOfNotNull(
                if (b.isNotBlank() && b != "nul") "btn:$b" else null,
                if (a.isNotBlank() && a != "nul") "axis:$a" else null,
            ).joinToString("+").ifBlank { "nul" }
        }
        return "l=${map["input_player1_l_btn"] ?: "nul"} r=${map["input_player1_r_btn"] ?: "nul"} l2=${trig("l2")} r2=${trig("r2")} dpad=${profile.dpadMode}"
    }

    fun buildInputProfilesDiagnostic(
        connected: List<ConnectedController>,
        profiles: Map<String, AndroidInputProfile>,
        editingKey: String,
        activeMode: String,
        fallbackLayout: String,
    ): String {
        val sb = StringBuilder()
        sb.appendLine("connected_controllers=${connected.size}")
        connected.forEach { sb.appendLine("controller=${describeController(it)}") }
        sb.appendLine("active_input_profile=$editingKey")
        sb.appendLine("input_profile_mode=${activeMode.ifBlank { "auto" }}")
        for ((k, p) in profiles.toSortedMap()) {
            val lay = resolvedLayout(p, connected, fallbackLayout)
            val binds = p.navMap.entries.sortedBy { it.key }.joinToString(",") { (ak, kc) ->
                val src = p.navSources[ak]?.substringBefore("(")?.ifBlank { "?" } ?: "default"
                "$ak=$kc($src)"
            }
            sb.appendLine("profile[$k]: layout=${p.buttonLayout} dpad=${p.dpadMode} override=${p.overrideInGame} summary=(${summarizeOverrides(p, lay)}) binds=[$binds]")
        }
        return sb.toString().trimEnd()
    }

    fun serializeProfiles(profiles: Map<String, AndroidInputProfile>): String {
        return json.encodeToString(profiles)
    }

    fun deserializeProfiles(raw: String?): Map<String, AndroidInputProfile> {
        if (raw.isNullOrBlank()) return emptyMap()
        return runCatching { json.decodeFromString<Map<String, AndroidInputProfile>>(raw) }.getOrDefault(emptyMap())
    }
}
