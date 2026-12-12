package com.easyeye.app.data

import android.content.Context
import androidx.core.content.edit
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import javax.inject.Inject
import javax.inject.Singleton

/** 外观主题：跟随系统、浅色、深色 */
enum class ThemeMode {
    SYSTEM,
    LIGHT,
    DARK,
    ;

    companion object {
        fun of(name: String?): ThemeMode = entries.firstOrNull { it.name == name } ?: SYSTEM
    }
}

/** 界面偏好，只保存在本机。 */
@Singleton
class UiPrefs
    @Inject
    constructor(
        @ApplicationContext context: Context,
    ) {
        private val prefs = context.getSharedPreferences("ui", Context.MODE_PRIVATE)

        private val _themeMode = MutableStateFlow(ThemeMode.of(prefs.getString(KEY_THEME, null)))
        val themeMode: StateFlow<ThemeMode> = _themeMode.asStateFlow()

        fun setThemeMode(mode: ThemeMode) {
            _themeMode.value = mode
            prefs.edit { putString(KEY_THEME, mode.name) }
        }

        private companion object {
            const val KEY_THEME = "theme"
        }
    }
