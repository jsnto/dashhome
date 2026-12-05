package com.jsnto.dashhome.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.data.Prefs
import kotlinx.coroutines.launch

/** The Server section (the app's own: the dashhome server URL). */
@Composable
internal fun ServerSection(
    url: String,
    urlMsg: String?,
    cfgErr: ApiException?,
    context: android.content.Context,
    scope: kotlinx.coroutines.CoroutineScope,
    onSaved: (String, String?) -> Unit,
) {
    var draft by remember { mutableStateOf(url) }
    OutlinedTextField(
        value = draft,
        onValueChange = { draft = it },
        label = { Text("Server URL") },
        placeholder = { Text("http://10.0.0.4:3000") },
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        modifier = Modifier.fillMaxWidth(),
    )
    Button(
        onClick = {
            val trimmed = draft.trim().trimEnd('/')
            if (trimmed.isBlank()) {
                onSaved(draft, "Enter the dashhome server URL.")
                return@Button
            }
            scope.launch {
                val msg = if (trimmed == DashApi.baseUrl) {
                    "Saved."
                } else {
                    val prev = DashApi.baseUrl
                    DashApi.baseUrl = trimmed
                    try {
                        DashApi.getConfig()
                        Prefs.setBase(context, trimmed)
                        "Saved — reconnected to $trimmed"
                    } catch (e: ApiException) {
                        DashApi.baseUrl = prev
                        if (e.status == -1) "Cannot reach $trimmed" else e.code
                    }
                }
                onSaved(trimmed, msg)
            }
        },
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 8.dp),
    ) {
        Text("Save")
    }
    urlMsg?.let {
        Text(it, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 6.dp))
    }
    cfgErr?.let {
        ErrorNote(it, modifier = Modifier.padding(top = 6.dp))
    }
}
