package kz.yerek.aireply.ui.feature.account

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch
import kz.yerek.aireply.R
import kz.yerek.aireply.data.account.EmailAddress
import kz.yerek.aireply.data.account.PhoneNumber
import kz.yerek.aireply.ui.LocalServices
import kz.yerek.aireply.ui.design.AuthColumn
import kz.yerek.aireply.ui.design.PrimaryButton
import kz.yerek.aireply.ui.design.Radius
import kz.yerek.aireply.ui.design.SecondaryButton
import kz.yerek.aireply.ui.design.Spacing

/** Step one of code sign-in: enter the e-mail address or WhatsApp number. */
@Composable
fun CodeSignInScreen(delivery: AccountController.CodeDelivery) {
    val services = LocalServices.current
    val account = services.account
    val state by account.state.collectAsStateWithLifecycle()
    val scope = rememberCoroutineScope()
    val focus = remember { FocusRequester() }

    val useWhatsApp = delivery == AccountController.CodeDelivery.WhatsApp
    val title = if (useWhatsApp) R.string.account_whatsapp_title else R.string.account_email_title
    val subtitle = if (useWhatsApp) R.string.account_whatsapp_subtitle else R.string.account_email_subtitle
    val label = if (useWhatsApp) R.string.account_phone_placeholder else R.string.account_email_placeholder
    var identifier by rememberSaveable(delivery) {
        mutableStateOf(if (useWhatsApp) state.pendingPhone else state.pendingEmail)
    }
    val plausible = if (useWhatsApp) {
        PhoneNumber.normalized(identifier) != null
    } else {
        EmailAddress.isPlausible(identifier)
    }

    BackHandler(enabled = !state.busy) { account.cancelCodeSignIn() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }

    fun submit() {
        if (!plausible || state.busy) return
        scope.launch { account.requestSignInCode(identifier, services.settings.effectiveAppLanguage.code) }
    }

    AuthColumn {
        Column(verticalArrangement = Arrangement.spacedBy(Spacing.xs)) {
            Text(
                stringResource(title),
                style = MaterialTheme.typography.headlineSmall
            )
            Text(
                stringResource(subtitle),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
        }

        OutlinedTextField(
            value = identifier,
            onValueChange = { identifier = it.trimStart() },
            label = { Text(stringResource(label)) },
            placeholder = if (useWhatsApp) {
                { Text("+7 701 123 45 67") }
            } else {
                null
            },
            enabled = !state.busy,
            singleLine = true,
            isError = state.errorMessage != null,
            keyboardOptions = KeyboardOptions(
                keyboardType = if (useWhatsApp) KeyboardType.Phone else KeyboardType.Email,
                imeAction = ImeAction.Go,
                autoCorrectEnabled = false
            ),
            keyboardActions = KeyboardActions(onGo = { submit() }),
            shape = RoundedCornerShape(Radius.medium),
            modifier = Modifier
                .fillMaxWidth()
                .focusRequester(focus)
        )

        state.errorMessage?.let { message ->
            Text(
                stringResource(message),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(Spacing.xs)) {
            PrimaryButton(
                text = stringResource(R.string.account_continue),
                enabled = plausible && !state.busy,
                loading = state.busy,
                onClick = ::submit
            )
            SecondaryButton(
                text = stringResource(R.string.common_back),
                enabled = !state.busy,
                modifier = Modifier.fillMaxWidth(),
                onClick = account::cancelCodeSignIn
            )
        }
    }
}
