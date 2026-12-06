package com.jsnto.dashhome.ui

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp

/** The live-update interval (PUT /api/config/refresh). */
@Composable
internal fun UpdatesSection(
    seconds: String,
    secMsg: String?,
    saving: Boolean,
    onSecondsChange: (String) -> Unit,
    onSave: (String) -> Unit,
) {
    Text(
        text = "How often the calendar widget re-fetches from the backend, and the Hermes push feed re-polls (5–3600 seconds).",
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
    )
    Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
        OutlinedTextField(
            value = seconds,
            onValueChange = onSecondsChange,
            label = { Text("Seconds (5–3600)") },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f),
        )
        Button(
            onClick = { onSave(seconds) },
            enabled = !saving,
            modifier = Modifier.padding(start = 8.dp),
        ) {
            Text(if (saving) "Saving…" else "Save")
        }
    }
    secMsg?.let {
        Text(it, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 6.dp))
    }
}
