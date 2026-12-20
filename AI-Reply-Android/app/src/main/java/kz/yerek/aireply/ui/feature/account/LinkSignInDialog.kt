package kz.yerek.aireply.ui.feature.account

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kz.yerek.aireply.R
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.data.account.EmailAddress
import kz.yerek.aireply.data.account.OtpCode
import kz.yerek.aireply.data.account.PhoneNumber
import kz.yerek.aireply.data.account.ResendCountdown
import kz.yerek.aireply.ui.LocalServices
import kz.yerek.aireply.ui.design.Spacing

/** Verify another credential while retaining the signed-in account. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LinkSignInDialog(
    delivery: AccountController.CodeDelivery,
    onDismiss: () -> Unit,
    initialPhone: String = "",
    optionalOffer: Boolean = false
) {
    val services = LocalServices.current
    val account = services.account
    val scope = rememberCoroutineScope()
    val language = services.settings.effectiveAppLanguage.code
    val useWhatsApp = delivery == AccountController.CodeDelivery.WhatsApp
    val title = if (useWhatsApp) R.string.settings_account_add_whatsapp else R.string.settings_account_add_email
    val instructions = if (useWhatsApp) R.string.account_whatsapp_subtitle else R.string.settings_account_add_email_body
    val codeSentTo = if (useWhatsApp) R.string.account_whatsapp_code_sent_to else R.string.account_code_sent_to
    val changeIdentifier = if (useWhatsApp) R.string.account_code_change_phone else R.string.account_code_change_email

    var identifier by rememberSaveable(delivery) {
        mutableStateOf(if (useWhatsApp) PhoneNumber.editable(initialPhone).orEmpty() else "")
    }
    var code by rememberSaveable { mutableStateOf("") }
    var sentTo by rememberSaveable { mutableStateOf<String?>(null) }
    var resendAt by rememberSaveable { mutableLongStateOf(0L) }
    var errorMessage by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val fieldDescription = stringResource(R.string.account_code_field)

    LaunchedEffect(resendAt) {
        now = System.currentTimeMillis()
        while (now < resendAt) {
            delay(250)
            now = System.currentTimeMillis()
        }
    }

    fun normalized(value: String): String? = if (useWhatsApp) {
        PhoneNumber.normalized(value)
    } else {
        EmailAddress.normalized(value).takeIf(EmailAddress::isPlausible)
    }

    fun messageFor(failure: Throwable): Int = when {
        useWhatsApp && (failure as? ApiException)?.error == ApiError.InvalidRequest ->
            R.string.account_error_invalid_phone
        useWhatsApp && (failure as? ApiException)?.error == ApiError.Conflict ->
            R.string.account_error_phone_already_set
        else -> AccountController.messageFor(failure)
    }

    fun requestCode(input: String) {
        val address = normalized(input) ?: return
        if (busy) return
        busy = true
        errorMessage = null
        scope.launch {
            try {
                resendAt = account.requestLinkCode(delivery, address, language)
                sentTo = address
                code = ""
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (failure: Throwable) {
                errorMessage = messageFor(failure)
                val cooldown = (failure as? ApiException)?.error as? ApiError.ResendCooldown
                if (sentTo == address && cooldown != null) {
                    val seconds = cooldown.retryAfterSeconds ?: AccountController.defaultResendSeconds(delivery)
                    resendAt = System.currentTimeMillis() + seconds.coerceAtLeast(0) * 1000L
                }
            } finally {
                busy = false
            }
        }
    }

    fun verify(value: String) {
        val address = sentTo ?: return
        if (busy || value.length != OtpCode.LENGTH) return
        busy = true
        errorMessage = null
        scope.launch {
            try {
                account.verifyLinkCode(delivery, address, value)
                onDismiss()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (failure: Throwable) {
                errorMessage = messageFor(failure)
                if (AccountController.codeIsSpent(failure)) code = ""
            } finally {
                busy = false
            }
        }
    }

    val address = sentTo
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(stringResource(title)) },
        text = {
            Column(
                modifier = Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(Spacing.s)
            ) {
                if (address == null) {
                    Text(
                        stringResource(instructions),
                        style = MaterialTheme.typography.bodyMedium
                    )
                    if (useWhatsApp) {
                        WhatsAppNumberField(
                            value = identifier,
                            onValueChange = { identifier = it },
                            enabled = !busy,
                            isError = errorMessage != null,
                            onSubmit = { requestCode(identifier) },
                            modifier = Modifier.fillMaxWidth()
                        )
                    } else {
                        OutlinedTextField(
                            value = identifier,
                            onValueChange = { identifier = it.trimStart() },
                            label = { Text(stringResource(R.string.account_email_placeholder)) },
                            enabled = !busy,
                            singleLine = true,
                            isError = errorMessage != null,
                            keyboardOptions = KeyboardOptions(
                                keyboardType = KeyboardType.Email,
                                imeAction = ImeAction.Go,
                                autoCorrectEnabled = false
                            ),
                            keyboardActions = KeyboardActions(onGo = { requestCode(identifier) }),
                            modifier = Modifier.fillMaxWidth()
                        )
                    }
                } else {
                    Text(
                        stringResource(codeSentTo, address),
                        style = MaterialTheme.typography.bodyMedium
                    )
                    OutlinedTextField(
                        value = code,
                        onValueChange = { value ->
                            val digits = OtpCode.sanitize(value)
                            code = digits
                            if (digits.length == OtpCode.LENGTH) verify(digits)
                        },
                        enabled = !busy,
                        singleLine = true,
                        isError = errorMessage != null,
                        textStyle = TextStyle(fontSize = 24.sp, letterSpacing = 6.sp, textAlign = TextAlign.Center),
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.NumberPassword,
                            imeAction = ImeAction.Done,
                            autoCorrectEnabled = false
                        ),
                        keyboardActions = KeyboardActions(onDone = { verify(code) }),
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics { contentDescription = fieldDescription }
                    )
                    val secondsLeft = ResendCountdown.secondsRemaining(resendAt, now)
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        TextButton(
                            enabled = secondsLeft == 0 && !busy,
                            onClick = { requestCode(address) }
                        ) {
                            Text(
                                if (secondsLeft > 0) {
                                    stringResource(R.string.account_code_resend_in, secondsLeft)
                                } else {
                                    stringResource(R.string.account_code_resend)
                                }
                            )
                        }
                        TextButton(
                            enabled = !busy,
                            onClick = {
                                sentTo = null
                                code = ""
                                errorMessage = null
                            }
                        ) { Text(stringResource(changeIdentifier)) }
                    }
                }
                errorMessage?.let { message ->
                    Text(
                        stringResource(message),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error
                    )
                }
            }
        },
        confirmButton = {
            if (address == null) {
                TextButton(
                    enabled = !busy && normalized(identifier) != null,
                    onClick = { requestCode(identifier) }
                ) { Text(stringResource(R.string.account_continue)) }
            } else {
                TextButton(
                    enabled = !busy && code.length == OtpCode.LENGTH,
                    onClick = { verify(code) }
                ) { Text(stringResource(R.string.account_code_confirm)) }
            }
        },
        dismissButton = {
            TextButton(enabled = !busy, onClick = onDismiss) {
                Text(stringResource(if (optionalOffer) R.string.registration_skip else R.string.common_cancel))
            }
        }
    )
}
