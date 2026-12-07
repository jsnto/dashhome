package com.jsnto.dashhome.data

import android.content.Context

/**
 * The app's client-side persistence: the dashhome server URL, the
 * user's light/dark theme choice, and the user's theme SET choice (the
 * board's look - the default family theme or one of the seasonal /
 * ambient sets; the web persists the set in
 * localStorage['dashhome-theme-set'], the mode in
 * localStorage['dashhome-theme']). The dashboard has no login, so these
 * are the only client-side settings; they live in SharedPreferences and
 * are restored into the app on startup (MainActivity) and when the app
 * (re)connects.
 */
object Prefs {

    private const val FILE = "dashhome"
    private const val KEY_BASE = "server_url"
    private const val KEY_THEME = "theme"
    private const val KEY_THEME_SET = "theme_set"

    private fun store(context: Context) =
        context.getSharedPreferences(FILE, Context.MODE_PRIVATE)

    /** The saved server URL; "" when no server is set. */
    fun base(context: Context): String =
        store(context).getString(KEY_BASE, "").orEmpty()

    fun setBase(context: Context, url: String) {
        store(context).edit().putString(KEY_BASE, url).apply()
    }

    fun hasServer(context: Context): Boolean =
        base(context).isNotBlank()

    fun clear(context: Context) {
        store(context).edit().remove(KEY_BASE).apply()
    }

    /**
     * The user's explicit theme choice ("light" or "dark"), or null when
     * the user never picked (the OS preference applies and is followed
     * live) - the web's readStoredTheme.
     */
    fun theme(context: Context): String? {
        val t = store(context).getString(KEY_THEME, null)
        return if (t == "light" || t == "dark") t else null
    }

    /** Persist the user's theme choice (the web's storeTheme). */
    fun setTheme(context: Context, theme: String) {
        if (theme == "light" || theme == "dark") {
            store(context).edit().putString(KEY_THEME, theme).apply()
        }
    }

    /**
     * The user's theme set choice (a registry id, the web's
     * localStorage['dashhome-theme-set']), or null when the user never
     * picked (the default set - the current look - applies). Out-of-
     * registry values read back as null (the web's readStoredThemeSet
     * validates the same way).
     */
    fun themeSet(context: Context): String? {
        val s = store(context).getString(KEY_THEME_SET, null)
        return s?.takeIf { com.jsnto.dashhome.ui.theme.isThemeSetId(it) }
    }

    /** Persist the user's theme set choice (the web's storeThemeSet). */
    fun setThemeSet(context: Context, id: String) {
        if (com.jsnto.dashhome.ui.theme.isThemeSetId(id)) {
            store(context).edit().putString(KEY_THEME_SET, id).apply()
        }
    }
}
