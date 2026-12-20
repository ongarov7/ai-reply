package kz.yerek.aireply.keyboard

import android.content.res.Configuration
import android.inputmethodservice.InputMethodService
import android.os.Build
import android.os.SystemClock
import android.text.InputType
import android.view.View
import android.view.WindowManager
import android.view.accessibility.AccessibilityManager
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.captionBar
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ComposeView
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.ViewCompositionStrategy
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExecutorCoroutineDispatcher
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kz.yerek.aireply.AIReplyApplication
import kz.yerek.aireply.BuildConfig
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.R
import kz.yerek.aireply.ServiceLocator
import kz.yerek.aireply.ai.AILimits
import kz.yerek.aireply.ai.AIReplyError
import kz.yerek.aireply.ai.AIReportController
import kz.yerek.aireply.ai.AIReportMode
import kz.yerek.aireply.ai.AccountPolishTransport
import kz.yerek.aireply.ai.AppStrings
import kz.yerek.aireply.ai.DebugPolishMock
import kz.yerek.aireply.ai.PolishService
import kz.yerek.aireply.core.lang.AppLanguage
import kz.yerek.aireply.core.lang.KeyboardLanguage
import kz.yerek.aireply.core.lang.KeyboardPlane
import kz.yerek.aireply.core.lang.TemplateNaming
import kz.yerek.aireply.data.account.LegalConfigDto
import kz.yerek.aireply.data.settings.DeviceStateStore
import kz.yerek.aireply.domain.model.ReplyConfiguration
import kz.yerek.aireply.domain.model.ReplyTemplate
import kz.yerek.aireply.domain.model.TemplateSummary
import kz.yerek.aireply.keyboard.autocorrect.AssetDictionarySource
import kz.yerek.aireply.keyboard.autocorrect.AutocorrectController
import kz.yerek.aireply.keyboard.autocorrect.AutocorrectDictionaries
import kz.yerek.aireply.keyboard.autocorrect.AutocorrectEngine
import kz.yerek.aireply.keyboard.autocorrect.PrefsLearnedWordsStore
import kz.yerek.aireply.keyboard.autocorrect.Suggestion
import kz.yerek.aireply.keyboard.emoji.AssetEmojiSource
import kz.yerek.aireply.keyboard.emoji.EmojiCatalogCache
import kz.yerek.aireply.keyboard.emoji.EmojiRecents
import kz.yerek.aireply.keyboard.emoji.PaintEmojiSupport
import kz.yerek.aireply.keyboard.emoji.PrefsEmojiRecentsStore
import kz.yerek.aireply.keyboard.input.ClipboardMiss
import kz.yerek.aireply.keyboard.input.ContextTextProvider
import kz.yerek.aireply.keyboard.input.HostField
import kz.yerek.aireply.keyboard.input.KeyboardStatus
import kz.yerek.aireply.keyboard.input.KeyboardTextFieldState
import kz.yerek.aireply.keyboard.input.ReplyContextSource
import kz.yerek.aireply.keyboard.layout.AutoCapitalization
import kz.yerek.aireply.keyboard.layout.Capitalization
import kz.yerek.aireply.keyboard.layout.FieldKeys
import kz.yerek.aireply.keyboard.layout.FieldKind
import kz.yerek.aireply.keyboard.layout.KeyboardGeometry
import kz.yerek.aireply.keyboard.layout.KeyboardLabels
import kz.yerek.aireply.keyboard.layout.KeyboardLayout
import kz.yerek.aireply.keyboard.layout.KeyboardSizing
import kz.yerek.aireply.keyboard.layout.PageOptions
import kz.yerek.aireply.keyboard.layout.PanelKind
import kz.yerek.aireply.keyboard.layout.PanelFit
import kz.yerek.aireply.keyboard.layout.ReturnFace
import kz.yerek.aireply.keyboard.layout.ShiftState
import kz.yerek.aireply.keyboard.layout.PunctuationSpaceShortcut
import kz.yerek.aireply.keyboard.layout.SpaceShortcut
import kz.yerek.aireply.keyboard.reply.ComposeSessionController
import kz.yerek.aireply.keyboard.reply.InstructionPolish
import kz.yerek.aireply.keyboard.reply.KeyboardPanels
import kz.yerek.aireply.keyboard.reply.ReplyComposerFlow
import kz.yerek.aireply.keyboard.reply.ReplySessionController
import kz.yerek.aireply.keyboard.ui.ComposerActions
import kz.yerek.aireply.keyboard.ui.ComposerModel
import kz.yerek.aireply.keyboard.ui.ComposerPanel
import kz.yerek.aireply.keyboard.ui.CreateActions
import kz.yerek.aireply.keyboard.ui.CreateModel
import kz.yerek.aireply.keyboard.ui.CreatePanel
import kz.yerek.aireply.keyboard.ui.EmojiCategoryBar
import kz.yerek.aireply.keyboard.ui.EmojiGrid
import kz.yerek.aireply.keyboard.ui.EmojiPanelState
import kz.yerek.aireply.keyboard.ui.KeySurfaceController
import kz.yerek.aireply.keyboard.ui.KeySurfaceListener
import kz.yerek.aireply.keyboard.ui.KeySurfaceState
import kz.yerek.aireply.keyboard.ui.KeyboardRoot
import kz.yerek.aireply.keyboard.ui.noticeKind
import kz.yerek.aireply.keyboard.ui.noticeText
import kz.yerek.aireply.keyboard.ui.PanelFocus
import kz.yerek.aireply.keyboard.ui.PersonaRow
import kz.yerek.aireply.keyboard.ui.QuickIntent
import kz.yerek.aireply.keyboard.ui.ReportActions
import kz.yerek.aireply.keyboard.ui.TypingAssist
import kz.yerek.aireply.keyboard.ui.TypingAssistActions
import kz.yerek.aireply.keyboard.ui.text
import kz.yerek.aireply.keyboard.ui.HostVoiceBar
import kz.yerek.aireply.keyboard.ui.VoiceActions
import kz.yerek.aireply.keyboard.ui.VoiceMeter
import kz.yerek.aireply.keyboard.ui.VoiceUi
import kz.yerek.aireply.keyboard.voice.DictationController
import kz.yerek.aireply.keyboard.voice.DictationEvent
import kz.yerek.aireply.keyboard.voice.DictationInsertion
import kz.yerek.aireply.keyboard.voice.DictationTarget
import kz.yerek.aireply.keyboard.voice.HostDictation
import kz.yerek.aireply.keyboard.voice.MicAccess
import kz.yerek.aireply.keyboard.voice.VoiceStatusText
import kz.yerek.aireply.platform.ReplyLog
import kz.yerek.aireply.ui.design.AIReplyTheme
import kz.yerek.aireply.voice.AudioRecordVoiceRecorder
import kz.yerek.aireply.voice.MicPermission
import kz.yerek.aireply.voice.RecognitionLanguage
import kz.yerek.aireply.voice.VoiceFiles
import java.io.File
import java.util.concurrent.Executors

/**
 * The AI Reply keyboard.
 *
 * WHAT IT PROMISES, and what every decision below is in service of:
 *
 *  * Typing never waits for anything. No disk read, no network call and no
 *    JSON parse happens on a key press; the key area is one canvas that a
 *    keystroke only redraws.
 *  * Native layouts (ҚАЗ / РУС / ENG), one keyboard height for all of them,
 *    and no dead zones between keys. The emoji page is one more page of the
 *    same height, reached from the key after ?123; the emoji typed last are
 *    kept on this phone only.
 *  * A reply or a message is only ever requested by the user tapping Reply,
 *    Write, Regenerate or Try again. Appearing, copying and typing start
 *    nothing - with one opt-out exception: after a pause in an instruction
 *    the user is writing, a cleaner version of THAT instruction may be
 *    suggested (smart correction on, server offers it). It spends no quota
 *    and never touches the copied message or a reply.
 *  * Smart correction is local: the dictionaries are on the phone, and the
 *    words typed into other apps never leave it.
 *  * The clipboard is read only on an explicit tap (a persona, Paste, or
 *    Reply to copied in Create).
 *  * Voice input fills a field and nothing else. It records only while its
 *    controls are on screen, 40 seconds at most; Done sends the finished
 *    recording through the AI Reply server to OpenAI `gpt-transcribe`, the
 *    words land at the caret, and Write or Reply still has to be tapped. The
 *    microphone closes whenever the keyboard goes away.
 *  * The user's words are never lost: an edited reply survives Regenerate,
 *    a failure keeps the instruction, and Insert puts exactly the text on
 *    screen into the field - after asking, if the field has text already.
 *  * The messenger's own Send button stays under the user's finger. This
 *    service inserts text and does nothing else.
 */
class ReplyKeyboardService : InputMethodService(), KeySurfaceListener {

    private lateinit var services: ServiceLocator
    private lateinit var viewHost: KeyboardViewHost
    private lateinit var hostField: HostField
    private lateinit var feedback: KeyFeedback
    private lateinit var replies: ReplySessionController
    private lateinit var compose: ComposeSessionController
    private lateinit var surface: KeySurfaceController
    private lateinit var autocorrect: AutocorrectController
    private lateinit var polish: InstructionPolish
    private lateinit var dictation: DictationController
    private lateinit var panels: KeyboardPanels
    private lateinit var reports: AIReportController

    /** One thread for suggestions, so typing never waits for them. */
    private val suggestionWorker: ExecutorCoroutineDispatcher =
        Executors.newSingleThreadExecutor { work -> Thread(work, "autocorrect").apply { isDaemon = true } }
            .asCoroutineDispatcher()

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val contextProvider = ContextTextProvider()

    /** The emoji page: its catalog, its scroll, and the emoji typed last. */
    private val emojiPanel = EmojiPanelState()
    private lateinit var emojiRecents: EmojiRecents
    private var emojiLoading = false

    private var inputView: ComposeView? = null

    // ------------------------------------------------------------------ state
    // Compose state, read by the composition. Small, and - except for shift -
    // unchanged by ordinary typing.

    private var language by mutableStateOf(KeyboardLanguage.KAZAKH)
    private var enabledLanguages by mutableStateOf(KeyboardLanguage.CYCLE_ORDER)
    private var plane by mutableStateOf(KeyboardPlane.LETTERS)
    private val shift = ShiftState()
    private var shiftMode by mutableStateOf(ShiftState.Mode.OFF)
    private var uiLanguage by mutableStateOf(AppLanguage.ENGLISH)
    private var chips by mutableStateOf<List<TemplateSummary>>(emptyList())
    private var selectedTemplateId by mutableStateOf<String?>(null)
    private var focus by mutableStateOf(PanelFocus.INSTRUCTION)
    private var sourceExpanded by mutableStateOf(false)
    private var showsGlobeKey by mutableStateOf(false)
    private var isSecureField by mutableStateOf(false)
    private var returnFace by mutableStateOf(ReturnFace.NEWLINE)
    /** The layout's own name on the space bar for a moment after a switch. */
    private var spaceCaption by mutableStateOf<String?>(null)
    private var spaceCaptionReset: Job? = null
    /** What the host field takes: its pad, its bottom-row key, a password's number row. */
    private var fieldKeys by mutableStateOf(FieldKeys())
    /** `features.ai_reports`, as the app or the last refresh stored it. */
    private var reportsEnabled by mutableStateOf(false)
    /** The server transcribes speech (`features.voice_transcription`), or a DEBUG mock stands in. */
    private var voiceOffered by mutableStateOf(false)
    /** The app's field takes voice input: plain text, not a password, no "no microphone" from the app. */
    private var hostTakesVoice by mutableStateOf(false)
    /** Between onStartInputView and onFinishInputView. */
    private var keyboardVisible = false
    /**
     * Moves on whenever the app hands the keyboard a different input - another
     * field, or the same one restarted - and not when the keyboard is merely
     * shown again over the same one. Voice words go in by themselves only
     * within one value of it.
     */
    private var hostInput = 0

    private var hostCapitalization = Capitalization.SENTENCES
    private var smartCorrection = true
    private var configurationLoadedAt = 0L
    private var lastSpaceTap = 0L
    private var lastShownNoted = 0L
    private lateinit var lastConfiguration: Configuration
    private var announcementStrings: Pair<AppLanguage, AppStrings>? = null

    // -------------------------------------------------------------- lifecycle

    override fun onCreate() {
        super.onCreate()
        services = AIReplyApplication.services(this)
        viewHost = KeyboardViewHost(this)
        viewHost.onCreate()
        hostField = HostField { currentInputConnection }
        feedback = KeyFeedback(this)
        feedback.hapticsEnabled = services.settings.keyboardHaptics
        replies = ReplySessionController(scope, services.replyService, services.draftNormalizer)
        replies.onAsyncChange = { refreshAutoShift() }
        compose = ComposeSessionController(scope, services.composeService, services.draftNormalizer)
        compose.onAsyncChange = { refreshAutoShift() }
        dictation = DictationController(
            scope = scope,
            newRecorder = { AudioRecordVoiceRecorder(this, voiceDirectory) },
            transcriber = services.voiceTranscriber,
            mic = microphone,
            clock = SystemClock::elapsedRealtime
        ).apply {
            onInstructionChanged = ::dictationInserted
            onEvent = ::voiceEvent
        }
        panels = KeyboardPanels(replies, compose, dictation, layout = { language }, layouts = { enabledLanguages })
        // Recordings a keyboard killed mid-way left behind.
        scope.launch(Dispatchers.IO) { VoiceFiles.sweep(voiceDirectory) }
        emojiRecents = EmojiRecents(PrefsEmojiRecentsStore(this))
        loadEmoji()
        reports = AIReportController(scope, services.aiReportSender, BuildConfig.VERSION_NAME)
        lastConfiguration = Configuration(resources.configuration)
        surface = KeySurfaceController(this)
        autocorrect = AutocorrectController(
            engine = AutocorrectEngine(
                AutocorrectDictionaries(AssetDictionarySource(assets)),
                PrefsLearnedWordsStore(this)
            ),
            host = hostField,
            scope = scope,
            worker = suggestionWorker
        )
        polish = InstructionPolish(scope, polishService(), SystemClock::uptimeMillis).apply {
            isAllowed = {
                smartCorrection && AILimits.features.instructionPolish && isComposing &&
                    activeFlow.stage == ReplyComposerFlow.Stage.Composing
            }
            inputLanguage = { language }
        }

        enabledLanguages = services.settings.enabledKeyboardLanguages
        language = services.settings.keyboardLanguage
        uiLanguage = services.settings.effectiveAppLanguage
        // Chip names cached by a build before the recipients were renamed are
        // rebuilt before the first frame draws them - a file read once per
        // install, never on a key press.
        if (!services.settings.templateSummariesAreCurrent) {
            runCatching { services.configuration.refreshTemplateSummariesIfStale() }
        }
        chips = cachedChips()
        selectedTemplateId = services.settings.lastTemplateId

        replies.uiLanguage = uiLanguage
        compose.uiLanguage = uiLanguage
        replies.inputLanguage = { language }
        compose.inputLanguage = { language }
        replies.configuration = ReplyConfiguration.INITIAL
    }

    /**
     * Built once and reused: `onCreateInputView` is called again after a
     * configuration change, not every time the keyboard is shown, so the
     * second appearance is a layout pass rather than a construction.
     */
    override fun onCreateInputView(): View {
        inputView?.let { existing ->
            (existing.parent as? android.view.ViewGroup)?.removeView(existing)
            return existing
        }
        val view = ComposeView(this).apply {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) isForceDarkAllowed = false
            setViewCompositionStrategy(ViewCompositionStrategy.DisposeOnDetachedFromWindow)
            setContent { KeyboardContent() }
        }
        viewHost.attachTo(view)
        // Compose also looks the owners up from the window's decor view.
        window?.window?.decorView?.let {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) it.isForceDarkAllowed = false
            viewHost.attachTo(it)
        }
        inputView = view
        return view
    }

    override fun onStartInputView(info: EditorInfo?, restarting: Boolean) {
        super.onStartInputView(info, restarting)
        window?.window?.let { imeWindow ->
            WindowCompat.getInsetsController(imeWindow, imeWindow.decorView)
                .isAppearanceLightNavigationBars = true
        }
        // A configuration rebuild can show the same editor again without
        // finishing its view or setting the restart flag. Keep its selected page.
        val keepPage = restarting || (keyboardVisible && info != null && info === hostField.editorInfo)
        if (restarting || info == null || info !== hostField.editorInfo) hostInput++
        hostField.startInput(info, restarting)
        isSecureField = hostField.isSecureField
        val previousField = fieldKeys
        readField(info)

        refreshSettings()
        autocorrect.startInput(info, smartCorrection, language)
        if (!keepPage) polish.reset()
        refreshGlobeKey()
        loadConfigurationIfNeeded()
        refreshLimitsIfStale()

        // A recent panel returns; in a password field, none does. A recording
        // the microphone dialog interrupted may start now; one for a field
        // that is no longer this one is dropped.
        keyboardVisible = true
        panels.keyboardShown(SystemClock.uptimeMillis(), isSecureField)
        // The field's own page - a number pad for numbers, phones and dates -
        // after the panels, which type letters. A restart of the same field
        // keeps the page the user chose.
        val opening = fieldKeys.startPlane(plane, previousField, keepPage, isComposing)
            .let { if (it == KeyboardPlane.EMOJI && !takesEmoji()) KeyboardPlane.LETTERS else it }
        if (!keepPage || opening != plane) {
            plane = opening
            shift.reset()
        }
        refreshAutoShift()
        viewHost.onShown()
        noteKeyboardShown()
    }

    /**
     * The keyboard is in use on this phone - the evidence the setup screen
     * cannot get from Android, which only says it is enabled and selected.
     * A time, kept to ten minutes, written off the main thread.
     */
    private fun noteKeyboardShown() {
        val now = System.currentTimeMillis()
        if (now - lastShownNoted in 0 until DeviceStateStore.KEYBOARD_SHOWN_RESOLUTION_MS) return
        lastShownNoted = now
        scope.launch(Dispatchers.IO) { services.deviceState.noteKeyboardShown(now) }
    }

    override fun onFinishInputView(finishingInput: Boolean) {
        super.onFinishInputView(finishingInput)
        keyboardHidden()
    }

    override fun onWindowHidden() {
        super.onWindowHidden()
        // The system can drop the window during a display change without
        // finishing the old input view.
        keyboardHidden()
    }

    private fun keyboardHidden() {
        if (!keyboardVisible) return
        keyboardVisible = false
        viewHost.onHidden()
        surface.cancelAll()
        // The word being typed stays exactly as typed.
        autocorrect.endWord()
        polish.dismiss()
        // An unfinished reply or Create is kept in memory for a few minutes,
        // so a trip to another chat does not cost the instruction. A running
        // request is stopped: no spinner survives the keyboard going away.
        // A recording pauses: the microphone is never open without the keyboard.
        panels.keyboardHidden(SystemClock.uptimeMillis())
        // A report half written is dropped; one already sent still arrives.
        reports.close()
    }

    /** A cover and the inner display can both be portrait. Pause before the controls move. */
    override fun onConfigurationChanged(newConfig: Configuration) {
        val previous = lastConfiguration
        if (newConfig.orientation != previous.orientation ||
            newConfig.screenWidthDp != previous.screenWidthDp ||
            newConfig.screenHeightDp != previous.screenHeightDp ||
            newConfig.densityDpi != previous.densityDpi
        ) {
            surface.cancelAll()
            dictation.pause()
        }
        previous.setTo(newConfig)
        super.onConfigurationChanged(newConfig)
    }

    override fun onUpdateSelection(
        oldSelStart: Int, oldSelEnd: Int, newSelStart: Int, newSelEnd: Int,
        candidatesStart: Int, candidatesEnd: Int
    ) {
        super.onUpdateSelection(oldSelStart, oldSelEnd, newSelStart, newSelEnd, candidatesStart, candidatesEnd)
        // An echo of the keyboard's own edit, or the caret moved in the host
        // (a tap, a paste, the app cleared the field after sending) - which
        // ends the word being typed where it stands.
        autocorrect.hostSelectionChanged(newSelStart, newSelEnd, candidatesStart, candidatesEnd)
        // Shift follows the caret, as Gboard's does.
        if (target == Target.HOST) refreshAutoShift()
    }

    override fun onFinishInput() {
        super.onFinishInput()
        // The connection is going away: forget the field, send nothing.
        hostField.endInput()
        autocorrect.clear()
    }

    /**
     * The system's own language switcher picked one of the three subtypes
     * declared in method.xml: follow it with the matching layout.
     */
    override fun onCurrentInputMethodSubtypeChanged(newSubtype: android.view.inputmethod.InputMethodSubtype?) {
        super.onCurrentInputMethodSubtypeChanged(newSubtype)
        @Suppress("DEPRECATION")
        val locale = newSubtype?.languageTag?.takeIf { it.isNotEmpty() } ?: newSubtype?.locale ?: return
        val picked = KeyboardLanguage.fromCode(locale.take(2).lowercase()) ?: return
        if (picked in enabledLanguages) switchLanguage(picked)
    }

    override fun onDestroy() {
        dictation.release()
        polish.dismiss()
        autocorrect.clear()
        replies.clear()
        compose.clear()
        viewHost.onDestroy()
        scope.cancel()
        suggestionWorker.close()
        inputView = null
        super.onDestroy()
    }

    /** Never take over the whole screen in landscape: it would hide the chat. */
    override fun onEvaluateFullscreenMode(): Boolean = false

    /**
     * The tallest the keyboard's window can be, dp: the display less the
     * status bar (or a cutout above it). Null before Android 11, which does
     * not say; the panels then go by what the window was measured to have.
     *
     * Not the window's own measure: its first pass runs against the whole
     * display, status bar included, and the next against the height the
     * first one asked for - planning a panel by either leaves a band under
     * the keys or takes lines from the request for nothing.
     */
    private fun windowHeightDp(): Float? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return null
        return runCatching {
            val metrics = getSystemService(WindowManager::class.java).currentWindowMetrics
            val top = metrics.windowInsets.getInsetsIgnoringVisibility(
                android.view.WindowInsets.Type.statusBars() or android.view.WindowInsets.Type.displayCutout()
            ).top
            (metrics.bounds.height() - top) / resources.displayMetrics.density
        }.getOrNull()
    }

    // ------------------------------------------------------------ composition

    @Composable
    private fun KeyboardContent() {
        val theme = KeyboardTheme(isDark = false)
        // Measure AFTER the navigation rail and cutout. The canvas, hit
        // targets and emoji overlays must use the very same usable width.
        val bars = WindowInsets.navigationBars.union(WindowInsets.captionBar)
            .union(WindowInsets.displayCutout.only(WindowInsetsSides.Horizontal))
        val maxKeyWidth = if (LocalConfiguration.current.screenHeightDp >= 560) 840.dp else Dp.Infinity
        BoxWithConstraints(
            Modifier.fillMaxWidth()
                .background(theme.background)
                .windowInsetsPadding(bars)
                .wrapContentWidth()
                .widthIn(max = maxKeyWidth)
        ) {
            KeyboardContentAtWidth(maxWidth.value, theme, bars.asPaddingValues().calculateBottomPadding().value)
        }
    }

    @Composable
    private fun KeyboardContentAtWidth(width: Float, theme: KeyboardTheme, navigationBar: Float) {
        val configuration = LocalConfiguration.current
        val density = LocalDensity.current.density
        val fontScale = LocalDensity.current.fontScale

        val screenHeight = configuration.screenHeightDp.toFloat()
        // The tallest the window can be and what lies under the keys: what
        // the panels plan with ([PanelFit.roomAbove]), once per window.
        val windowHeight = remember(configuration.orientation, configuration.screenWidthDp, configuration.screenHeightDp, density) {
            windowHeightDp()
        }
        val sizing = KeyboardSizing(width, KeyboardSizing.isLandscape(width, screenHeight), density)
        // ONE height for every page of every enabled layout.
        val natural = sizing.keyAreaHeight(KeyboardLayout.maximumRowCount(enabledLanguages), screenHeight)
        val areaHeight = sizing.pixel(PanelFit.fitKeyHeight(natural, windowHeight, navigationBar, sizing.isLandscape))
        val composing = isComposing
        // No emoji key (owner's decision, 20.11.2026, after user complaints
        // about the crowded bottom row): the space bar takes its room.
        val options = PageOptions(
            showsGlobeKey = showsGlobeKey,
            showsLanguageKey = enabledLanguages.size > 1,
            // The composer's fields are plain text whatever the host field is.
            field = if (composing) FieldKind.TEXT else fieldKeys.kind,
            signed = fieldKeys.signed,
            decimal = fieldKeys.decimal,
            // A row of digits over the letters in a password field, where the
            // keyboard's one height has room for them.
            numberRow = !composing && fieldKeys.password && KeyboardLayout.numberRowFits(language, enabledLanguages)
        )
        val page = remember(language, plane, options, sizing, areaHeight) {
            KeyboardGeometry.layout(KeyboardLayout.page(language, plane, options), sizing, areaHeight)
        }

        val strings = remember(uiLanguage) { services.strings(uiLanguage) }
        val voice = voiceUi()
        // A recording of the app's field belongs to the persona row's bar, not to a panel.
        val panelVoice = if (dictation.target is DictationTarget.Host || dictation.messageForHost) VoiceUi.IDLE else voice
        val intents = remember(uiLanguage) { quickIntents(strings) }
        val createIntents = remember(uiLanguage) { composeIntents(strings) }
        val flow = activeFlow
        val keys = KeySurfaceState(
            layout = page,
            labels = KeyboardLabels(language),
            shiftMode = shiftMode,
            // Inside the composer return is a newline; it never reaches the
            // messenger's Send while a reply is open.
            returnFace = if (composing) ReturnFace.NEWLINE else returnFace,
            // Tinted where the key confirms an action, as on the system keyboards.
            returnProminent = !composing && returnFace != ReturnFace.NEWLINE && returnFace != ReturnFace.NEXT &&
                returnFace != ReturnFace.PREVIOUS,
            // With a reply on screen, return starts editing it like any key.
            returnEnabled = !composing || target == Target.COMPOSER ||
                flow.stage == ReplyComposerFlow.Stage.Result,
            spaceCaption = spaceCaption ?: KeyboardLabels(language).space,
            // Nothing to type into while a report is open either.
            dimmed = composing && (flow.isGenerating || reports.isOpen),
            languages = enabledLanguages
        )

        AIReplyTheme {
            KeyboardRoot(
                theme = theme,
                keys = keys,
                controller = surface,
                onAccessibilityKey = { key ->
                    if (key == KeyboardKey.Backspace) onDelete(word = false) else onKeyCommit(key)
                },
                panel = { laid ->
                    when (laid.kind) {
                        PanelKind.EMOJI_GRID -> EmojiGrid(emojiPanel, laid, theme, keys.labels, keys.dimmed, ::typeEmoji)
                        PanelKind.EMOJI_CATEGORIES -> EmojiCategoryBar(emojiPanel, laid, theme, keys.labels) {
                            feedback.onKeyPress(inputView)
                        }
                    }
                },
                top = {
                    val session = replies.session
                    val created = compose.session
                    val voiceLines = PanelFit.voiceLines(sizing.isLandscape)
                    val compact = PanelFit.compact(sizing.isLandscape)
                    if (created != null || (session != null && composing)) {
                        // The window's height less the keys: what a panel may take,
                        // so on a phone on its side the space bar stays on screen.
                        // It changes with the window, never with a keystroke. Create
                        // plans its request field for it; either panel is capped at
                        // it, and its fields give way for whatever else is on show.
                        BoxWithConstraints(Modifier.fillMaxWidth()) {
                            val measured = if (constraints.hasBoundedHeight) maxHeight.value - areaHeight else Float.POSITIVE_INFINITY
                            val room = PanelFit.roomAbove(windowHeight, navigationBar, areaHeight) ?: measured
                            val cap = minOf(room, measured)
                            val fit = if (cap.isFinite()) Modifier.heightIn(max = cap.coerceAtLeast(0f).dp) else Modifier
                            if (created != null) {
                                val notice = noticeKind(created.flow, noticeText(strings, created.flow.error, created.clipboardMiss))
                                CreatePanel(
                                    model = CreateModel(
                                        session = created,
                                        intents = createIntents,
                                        instructionLines = PanelFit.createInstructionLines(
                                            room,
                                            preferred = if (screenHeight >= 700f) 4 else 3,
                                            compact = compact,
                                            notice = PanelFit.createNotice(notice, compact, fontScale)
                                        ),
                                        maxFieldLines = if (screenHeight >= 700f) 7 else 4,
                                        assist = typingAssist(created.instruction),
                                        instructionLimit = AILimits.current.instructionCharacters,
                                        voice = panelVoice,
                                        voiceLines = voiceLines,
                                        compact = compact,
                                        canReport = reportsEnabled && created.flow.reportableText != null,
                                        report = reports.draft?.takeIf {
                                            it.mode == AIReportMode.COMPOSE && reportsEnabled &&
                                                created.flow.reportableText != null
                                        }
                                    ),
                                    actions = createActions,
                                    strings = strings,
                                    theme = theme,
                                    modifier = fit
                                )
                            } else if (session != null) {
                                ComposerPanel(
                                    model = ComposerModel(
                                        personaName = TemplateNaming.displayName(services.localized(uiLanguage), session.template),
                                        session = session,
                                        focus = focus,
                                        sourceExpanded = sourceExpanded,
                                        sourceLimit = AILimits.current.sourceCharacters,
                                        instructionLimit = AILimits.current.instructionCharacters,
                                        voice = panelVoice,
                                        intents = intents,
                                        maxFieldLines = if (screenHeight >= 700f) 5 else 3,
                                        assist = typingAssist(session.instruction),
                                        voiceLines = voiceLines,
                                        canReport = reportsEnabled && session.flow.reportableText != null,
                                        report = reports.draft?.takeIf {
                                            it.mode == AIReportMode.REPLY && reportsEnabled &&
                                                session.flow.reportableText != null
                                        },
                                        compact = compact
                                    ),
                                    actions = composerActions,
                                    strings = strings,
                                    theme = theme,
                                    modifier = fit
                                )
                            }
                        }
                    } else if (dictation.showsHostBar) {
                        // Voice input for the app's field, at the row's height.
                        HostVoiceBar(voice, voiceActions, strings, theme)
                    } else {
                        PersonaRow(
                            chips = chips,
                            languageCode = uiLanguage.code,
                            selectedId = selectedTemplateId,
                            notice = if (isSecureField) strings[R.string.kb_secure_field] else null,
                            theme = theme,
                            strings = strings,
                            onSelect = ::startReply,
                            onCreate = ::startCompose,
                            suggestions = if (autocorrect.place == AutocorrectController.Place.HOST) {
                                autocorrect.suggestions
                            } else {
                                emptyList()
                            },
                            onPick = ::pickSuggestion,
                            onMic = if (voiceOffered && hostTakesVoice && !isSecureField) ::startHostDictation else null
                        )
                    }
                }
            )
        }
    }

    private val composerActions by lazy {
        ComposerActions(
            onPersona = {
                leaveFields()
                reports.close()
                panels.putReplyAside()
                refreshAutoShift()
            },
            onClose = ::closeComposer,
            onPaste = ::pasteSource,
            onToggleSource = {
                autocorrect.clear()
                sourceExpanded = !sourceExpanded
                if (!sourceExpanded && focus == PanelFocus.SOURCE) focus = PanelFocus.INSTRUCTION
                // Opened empty, the card is there to be typed into.
                if (sourceExpanded && replies.flow.stage == ReplyComposerFlow.Stage.Composing &&
                    replies.session?.source?.text?.isBlank() == true
                ) focus = PanelFocus.SOURCE
                polish.focusMoved(activeField)
                refreshAutoShift()
            },
            onClearSource = {
                autocorrect.clear()
                replies.session?.source?.clear()
                replies.composerEdited()
                sourceExpanded = false
                focus = PanelFocus.INSTRUCTION
                refreshAutoShift()
            },
            onFieldTap = ::tapField,
            onPrimary = {
                leaveFields()
                panels.primaryTapped()
                refreshAutoShift()
            },
            onIntent = ::applyIntent,
            onBack = {
                replies.back()
                focus = PanelFocus.INSTRUCTION
                refreshAutoShift()
            },
            onRegenerate = {
                leaveFields()
                if (replies.flow.generationOrigin == ReplyComposerFlow.Origin.RESULT) replies.stop() else replies.generate()
                refreshAutoShift()
            },
            onEdit = {
                leaveFields()
                replies.toggleEditing()
                if (replies.flow.isEditingDraft) focus = PanelFocus.DRAFT
                refreshAutoShift()
            },
            onInsert = ::insertReply,
            onPreviousVersion = replies::showPreviousVersion,
            onNextVersion = replies::showNextVersion,
            onConflict = ::resolveConflict,
            onMic = ::startPanelDictation,
            assist = assistActions,
            report = reportActions,
            voice = voiceActions,
            onOpenApp = ::openPurchase
        )
    }

    private val createActions by lazy {
        CreateActions(
            onClose = ::closeComposer,
            onNew = {
                leaveFields()
                reports.close()
                panels.startOver()
                focus = PanelFocus.INSTRUCTION
                refreshAutoShift()
            },
            onFieldTap = ::tapField,
            onPrimary = {
                leaveFields()
                panels.primaryTapped()
                refreshAutoShift()
            },
            onIntent = ::applyIntent,
            onBack = {
                compose.back()
                focus = PanelFocus.INSTRUCTION
                refreshAutoShift()
            },
            onRegenerate = {
                leaveFields()
                if (compose.flow.generationOrigin == ReplyComposerFlow.Origin.RESULT) compose.stop() else compose.generate()
                refreshAutoShift()
            },
            onEdit = {
                leaveFields()
                compose.toggleEditing()
                if (compose.flow.isEditingDraft) focus = PanelFocus.DRAFT
                refreshAutoShift()
            },
            onInsert = ::insertReply,
            onPreviousVersion = compose::showPreviousVersion,
            onNextVersion = compose::showNextVersion,
            onConflict = ::resolveConflict,
            assist = assistActions,
            onMic = ::startPanelDictation,
            onReplyToCopied = ::replyToCopied,
            report = reportActions,
            voice = voiceActions,
            onOpenApp = ::openPurchase
        )
    }

    /**
     * "Open AI Reply" under «Лимит ответов исчерпан»: where the app has more
     * replies ([KeyboardAppLink.limit] - the purchase screen when the server
     * sells them, else the plans). The panel is kept as it is, so after
     * buying the same request is one tap away.
     */
    private fun openPurchase() {
        leaveFields()
        KeyboardAppLink.open(this, KeyboardAppLink.limit(AILimits.features))
    }

    /** Pause, Resume, Done, Cancel, Try again, Insert and Undo - for the app's field and the panels alike. */
    private val voiceActions by lazy {
        VoiceActions(
            onPause = dictation::pause,
            onResume = dictation::resume,
            onFinish = dictation::finish,
            onCancel = {
                dictation.cancel()
                refreshAutoShift()
            },
            onRetry = dictation::retry,
            onInsert = {
                dictation.insertReviewed()
                refreshAutoShift()
            },
            onUndo = dictation::undo,
            onRestart = ::startHostDictation
        )
    }

    /**
     * Report under a result, in either panel: about what the model wrote for
     * the version on screen, never the user's edits or the copied message.
     */
    private val reportActions by lazy {
        ReportActions(
            onToggle = {
                if (reports.isOpen) {
                    reports.close()
                } else {
                    val mode = if (compose.isActive) AIReportMode.COMPOSE else AIReportMode.REPLY
                    activeFlow.reportableText?.let { text ->
                        leaveFields()
                        reports.open(mode, text)
                    }
                }
            },
            onSend = { reports.send() },
            onCancel = { reports.close() }
        )
    }

    private val assistActions by lazy {
        TypingAssistActions(
            onPick = ::pickSuggestion,
            onAcceptPolish = {
                if (polish.acceptsSlotTap()) {
                    autocorrect.clear()
                    polish.accept()?.let { field -> fieldEdited(field, byUser = false) }
                    refreshAutoShift()
                }
            },
            onUndoPolish = {
                if (polish.acceptsSlotTap()) {
                    autocorrect.clear()
                    polish.undo()?.let { field -> fieldEdited(field, byUser = false) }
                    refreshAutoShift()
                }
            }
        )
    }

    /**
     * What replaces the intents while [instruction]'s panel is composing: the
     * word suggestions, or the polish chip / its Undo for that instruction -
     * only while the instruction is the field being typed in, so editing the
     * copied message shows that field's own suggestions.
     */
    private fun typingAssist(instruction: KeyboardTextFieldState): TypingAssist {
        val typingIn = activeField?.takeIf { it === instruction }
        return TypingAssist(
            suggestions = if (autocorrect.place == AutocorrectController.Place.COMPOSER) autocorrect.suggestions else emptyList(),
            polished = polish.offerFor(typingIn),
            canUndoPolish = polish.canUndo(typingIn)
        )
    }

    /** Leaving the fields for an action (a request, a stage change): no strip, no chip, nothing pending. */
    private fun leaveFields() {
        autocorrect.clear()
        polish.dismiss()
    }

    /**
     * An AI panel is open: the reply composer, or Create. At most one - Create
     * drops any reply session when it opens, and a persona chip drops Create.
     */
    private val isComposing: Boolean get() = compose.isActive || replies.isComposing

    /** The stages of whichever panel is open. */
    private val activeFlow: ReplyComposerFlow get() = if (compose.isActive) compose.flow else replies.flow

    // -------------------------------------------------------------- key input

    /**
     * Where a keystroke goes. Exactly three destinations and no guessing:
     * the host's field, the composer field in focus, or nowhere (while a
     * request runs, or while the "field is not empty" question is up).
     */
    private enum class Target { HOST, COMPOSER, NOWHERE }

    private val target: Target
        get() = when {
            !isComposing -> Target.HOST
            activeField != null -> Target.COMPOSER
            else -> Target.NOWHERE
        }

    private val activeField: KeyboardTextFieldState?
        get() {
            compose.session?.let { created ->
                return when (created.flow.stage) {
                    ReplyComposerFlow.Stage.Composing -> created.instruction
                    ReplyComposerFlow.Stage.Editing -> created.draft
                    else -> null
                }
            }
            val session = replies.session ?: return null
            if (replies.isSuspended) return null
            return when (session.flow.stage) {
                ReplyComposerFlow.Stage.Composing ->
                    if (focus == PanelFocus.SOURCE && sourceExpanded) session.source else session.instruction
                ReplyComposerFlow.Stage.Editing -> session.draft
                else -> null
            }
        }

    /** With a reply on screen, typing means "let me change it". */
    private fun prepareComposerForTyping() {
        // An open report keeps the reply as it is: the keys wait.
        if (!isComposing || activeField != null || reports.isOpen) return
        val editing = if (compose.isActive) compose.beginEditingForTyping() else replies.beginEditingForTyping()
        if (editing) focus = PanelFocus.DRAFT
    }

    override fun onKeyDown(key: KeyboardKey) {
        // Typing takes over from a recording: it pauses before the click and
        // the vibration, so neither ends up in the audio.
        if (key.types) dictation.keyPressed()
        feedback.onKeyPress(inputView)
    }

    /** A key that edits text, as opposed to Shift, the planes, the layout and the globe. */
    private val KeyboardKey.types: Boolean
        get() = this is KeyboardKey.Character || this == KeyboardKey.Backspace ||
            this == KeyboardKey.Space || this == KeyboardKey.Return

    override fun onKeyCommit(key: KeyboardKey) {
        // The accessibility path has no key-down: the recording pauses here too.
        if (key.types) dictation.keyPressed()
        when (key) {
            is KeyboardKey.Character -> typeCharacter(key.value)
            KeyboardKey.Shift -> {
                shift.tap(SystemClock.uptimeMillis())
                shiftMode = shift.mode
            }
            KeyboardKey.Backspace -> onDelete(word = false)
            KeyboardKey.Space -> typeSpace()
            KeyboardKey.Return -> pressReturn()
            is KeyboardKey.Plane -> {
                if (key.target == KeyboardPlane.EMOJI) openEmoji()
                plane = key.target
                // The emoji page is a detour from the letters: ABC brings them
                // back as they were, caps lock included.
                if (key.target != KeyboardPlane.LETTERS && key.target != KeyboardPlane.EMOJI) shift.reset()
                refreshAutoShift()
            }
            KeyboardKey.Layout -> switchLanguage(language.next(enabledLanguages))
            KeyboardKey.Globe -> switchToNextKeyboard()
        }
    }

    override fun onTextCommit(text: String) {
        dictation.keyPressed()
        prepareComposerForTyping()
        insert(text)
        shift.characterTyped()
        refreshAutoShift()
    }

    /**
     * An emoji tapped on the emoji page: typed like a key - into the app's
     * field (the word being typed ends as typed first) or into the panel's
     * field - and remembered as recent once it went in.
     */
    private fun typeEmoji(emoji: String) {
        dictation.keyPressed()
        feedback.onKeyPress(inputView)
        prepareComposerForTyping()
        val inserted = when (target) {
            Target.HOST -> {
                insert(emoji)
                true
            }
            Target.COMPOSER -> activeField?.let { field ->
                val before = field.text
                insert(emoji)
                field.text != before
            } ?: false
            Target.NOWHERE -> false
        }
        // An emoji between two spaces is not the double-space full stop.
        lastSpaceTap = 0
        if (inserted) emojiRecents.record(emoji)
        refreshAutoShift()
    }

    /** The emoji page opens: the recent emoji as they are now, and the catalog if it is not read yet. */
    private fun openEmoji() {
        emojiPanel.opened(emojiRecents.items)
        if (emojiPanel.catalog?.size?.let { it > 0 } != true) loadEmoji()
    }

    /**
     * The catalog and the recent emoji, read and checked against the font
     * off the main thread - once per process, on the keyboard's creation.
     */
    private fun loadEmoji() {
        if (emojiLoading) return
        emojiLoading = true
        scope.launch {
            withContext(Dispatchers.IO) { emojiRecents.load() }
            val catalog = withContext(Dispatchers.Default) {
                EmojiCatalogCache.load(AssetEmojiSource(assets), PaintEmojiSupport())
            }
            emojiLoading = false
            emojiPanel.catalogLoaded(catalog)
        }
    }

    /** The emoji page may stay up: never in a password, an address or a number. */
    private fun takesEmoji(): Boolean = !isSecureField && (isComposing || fieldKeys.takesEmoji)

    /** Back to the letters from the emoji page where emoji no longer belong. */
    private fun leaveEmojiIfRefused() {
        if (plane == KeyboardPlane.EMOJI && !takesEmoji()) plane = KeyboardPlane.LETTERS
    }

    override fun onDelete(word: Boolean) {
        dictation.keyPressed()
        prepareComposerForTyping()
        when (target) {
            Target.HOST -> when {
                word -> {
                    autocorrect.endWord()
                    hostField.deleteWordBackward()
                }
                // Undoes the correction just applied, or edits the word being typed.
                autocorrect.deleteInHost() -> Unit
                else -> hostField.deleteBackward()
            }
            Target.COMPOSER -> activeField?.let { field ->
                val limit = limitFor(field)
                val corrects = correctsField(field)
                val changed = when {
                    word -> field.deleteWordBackward()
                    corrects && autocorrect.deleteInField(field, limit) -> true
                    else -> field.deleteBackward()
                }
                if (changed) {
                    if (corrects) autocorrect.fieldChanged(field, limit)
                    fieldEdited(field)
                }
            }
            Target.NOWHERE -> Unit
        }
        refreshAutoShift()
    }

    override fun onMoveCursor(offset: Int) {
        dictation.keyPressed()
        when (target) {
            Target.HOST -> {
                autocorrect.endWord()
                hostField.moveCursorBy(offset)
            }
            Target.COMPOSER -> activeField?.let { field ->
                field.moveCursorBy(offset)
                if (correctsField(field)) autocorrect.fieldChanged(field, limitFor(field)) else autocorrect.clear()
            }
            Target.NOWHERE -> {
                // Moving the caret in a reply on screen starts editing it.
                prepareComposerForTyping()
                activeField?.moveCursorBy(offset)
            }
        }
        refreshAutoShift()
    }

    override fun onShowInputMethodPicker() = showKeyboardPicker()

    override fun onLanguagePicked(language: KeyboardLanguage) = switchLanguage(language)

    private fun typeCharacter(value: String) {
        prepareComposerForTyping()
        val text = if (plane == KeyboardPlane.LETTERS) shift.apply(value) else value
        insert(text)
        if (plane == KeyboardPlane.LETTERS) shift.characterTyped()
        if (PunctuationSpaceShortcut.apostropheReturnsToLetters(plane, value, takesSentenceShortcuts)) plane = KeyboardPlane.LETTERS
        refreshAutoShift()
    }

    /** No ". " in a number, phone or date field: digits are not a sentence. */
    private val takesSentenceShortcuts: Boolean
        get() = target != Target.HOST || (!isSecureField && fieldKeys.takesSentenceShortcuts)

    private fun typeSpace() {
        prepareComposerForTyping()
        val now = SystemClock.uptimeMillis()
        val sentences = takesSentenceShortcuts
        val before = textBeforeCursor()
        val returnsToLetters = PunctuationSpaceShortcut.returnsToLetters(plane, before, sentences)
        if (sentences && SpaceShortcut.shouldInsertPeriod(before, now - lastSpaceTap)) {
            // ". " - the system keyboards' behaviour.
            when (target) {
                Target.HOST -> hostField.batch {
                    hostField.deleteBackward()
                    insert(". ")
                }
                Target.COMPOSER -> {
                    activeField?.deleteBackward()
                    insert(". ")
                }
                Target.NOWHERE -> Unit
            }
            lastSpaceTap = 0
        } else {
            insert(" ")
            lastSpaceTap = now
        }
        // A sentence ends its punctuation detour; numeric runs and specialized
        // fields keep the page the user chose. This changes state only, not the view.
        if (returnsToLetters) plane = KeyboardPlane.LETTERS
        refreshAutoShift()
    }

    private fun pressReturn() {
        prepareComposerForTyping()
        when (target) {
            // Inside the composer return is a newline in the field; it never
            // reaches the messenger's Send action while a reply is open.
            Target.COMPOSER -> insert("\n")
            // A new line ends the word like a space; Send takes the word as typed.
            Target.HOST -> if (hostField.returnIsNewline) {
                insert("\n")
            } else {
                autocorrect.endWord()
                hostField.sendReturn()
            }
            Target.NOWHERE -> Unit
        }
        refreshAutoShift()
    }

    private fun insert(text: String) {
        when (target) {
            Target.HOST -> autocorrect.typeInHost(text)
            Target.COMPOSER -> activeField?.let { field ->
                val limit = limitFor(field)
                val edited = if (correctsField(field)) {
                    autocorrect.typeInField(field, text, limit)
                } else {
                    field.insert(text, limit)
                }
                if (edited) fieldEdited(field)
            }
            Target.NOWHERE -> Unit
        }
    }

    /** The instruction has the server's character limit; the other fields have none. */
    private fun limitFor(field: KeyboardTextFieldState): Int? {
        val instruction = compose.session?.instruction ?: replies.session?.instruction
        return if (field === instruction) AILimits.current.instructionCharacters else null
    }

    /**
     * Smart correction in the keyboard's own fields: while composing (the
     * intents' row is there for the strip), not in a reply being edited.
     */
    private fun correctsField(field: KeyboardTextFieldState): Boolean =
        autocorrect.correctsFields && field !== compose.session?.draft && field !== replies.session?.draft &&
            activeFlow.correctsTyping

    /**
     * A composer field changed. [byUser]: typed, dictated or an intent - which
     * also asks for a polish of the instruction after a pause; a polish taken
     * or undone is not.
     */
    private fun fieldEdited(field: KeyboardTextFieldState, byUser: Boolean = true) {
        // A dictation message ("nothing was heard", the limit) is about the
        // text as it was; the user has moved on.
        if (byUser) dictation.userEdited()
        compose.session?.let { created ->
            if (field === created.draft) compose.draftEdited() else compose.instructionEdited()
            if (byUser && field === created.instruction) polish.edited(field)
            return
        }
        val session = replies.session ?: return
        if (field === session.draft) replies.draftEdited() else replies.composerEdited()
        if (byUser && field === session.instruction) polish.edited(field)
    }

    /** A tap on the strip: the word being typed becomes the suggestion. */
    private fun pickSuggestion(suggestion: Suggestion) {
        val field = if (autocorrect.place == AutocorrectController.Place.COMPOSER) activeField else null
        if (autocorrect.pick(suggestion) && field != null) fieldEdited(field)
        // The space after the picked word is the keyboard's: a space typed
        // next is not the start of the double-space full stop (as on iOS).
        lastSpaceTap = 0
        refreshAutoShift()
    }

    private fun textBeforeCursor(): String? = when (target) {
        Target.HOST -> hostField.textBeforeCursor(AUTOSHIFT_WINDOW)
        Target.COMPOSER -> activeField?.textBeforeCursor()
        // A reply on screen: the next keystroke edits it at its caret.
        Target.NOWHERE -> compose.session
            ?.takeIf { it.flow.stage == ReplyComposerFlow.Stage.Result }
            ?.draft?.textBeforeCursor()
            ?: replies.session
                ?.takeIf { it.flow.stage == ReplyComposerFlow.Stage.Result }
                ?.draft?.textBeforeCursor()
    }

    private fun refreshAutoShift() {
        if (plane == KeyboardPlane.LETTERS) {
            val before = textBeforeCursor()
            // While nothing can be typed the keys keep their case.
            if (before != null || target != Target.NOWHERE) {
                val mode = if (target == Target.HOST) hostCapitalization else Capitalization.SENTENCES
                shift.applyAutomatic(AutoCapitalization.shouldCapitalize(before, mode))
            }
        }
        shiftMode = shift.mode
    }

    private fun switchLanguage(next: KeyboardLanguage) {
        if (next == language && (plane == KeyboardPlane.LETTERS || plane.isPad)) return
        // A recording in the old layout's language ends here, keeping its words.
        if (next != language) panels.layoutChanged()
        language = next
        autocorrect.switchLanguage(next)
        // A pad has no language (the system's switcher can still change it): it stays.
        if (!plane.isPad) plane = KeyboardPlane.LETTERS
        // Off the main thread: it only matters to the next launch.
        scope.launch(Dispatchers.IO) { services.settings.keyboardLanguage = next }
        refreshAutoShift()
        flashLanguageName()
    }

    /** The layout's name on the space bar for a moment, confirming a switch. */
    private fun flashLanguageName() {
        spaceCaptionReset?.cancel()
        spaceCaption = language.nativeName
        spaceCaptionReset = scope.launch {
            delay(1_200)
            spaceCaption = null
        }
    }

    // ------------------------------------------------------------ host field

    /** What the host field is and wants, from its EditorInfo. */
    private fun readField(info: EditorInfo?) {
        val type = info?.inputType ?: 0
        val textClass = (type and InputType.TYPE_MASK_CLASS) == InputType.TYPE_CLASS_TEXT
        fieldKeys = FieldKeys.of(type)
        // Voice into a plain text field only - never a password, an address or
        // a number, and never where the app asked keyboards for no microphone.
        hostTakesVoice = textClass && !isSecureField && fieldKeys.kind == FieldKind.TEXT && !refusesMicrophone(info)
        hostCapitalization = when {
            !textClass || isSecureField || fieldKeys.kind != FieldKind.TEXT -> Capitalization.NONE
            type and InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS != 0 -> Capitalization.CHARACTERS
            type and InputType.TYPE_TEXT_FLAG_CAP_WORDS != 0 -> Capitalization.WORDS
            // Most messengers set no flag at all but expect sentence case.
            else -> Capitalization.SENTENCES
        }

        val options = info?.imeOptions ?: 0
        val multiline = type and InputType.TYPE_TEXT_FLAG_MULTI_LINE != 0
        val noEnterAction = options and EditorInfo.IME_FLAG_NO_ENTER_ACTION != 0
        returnFace = if (multiline || noEnterAction) {
            ReturnFace.NEWLINE
        } else {
            when (options and EditorInfo.IME_MASK_ACTION) {
                EditorInfo.IME_ACTION_SEND -> ReturnFace.SEND
                EditorInfo.IME_ACTION_SEARCH -> ReturnFace.SEARCH
                EditorInfo.IME_ACTION_GO -> ReturnFace.GO
                EditorInfo.IME_ACTION_NEXT -> ReturnFace.NEXT
                EditorInfo.IME_ACTION_PREVIOUS -> ReturnFace.PREVIOUS
                EditorInfo.IME_ACTION_DONE -> ReturnFace.DONE
                else -> ReturnFace.NEWLINE
            }
        }
    }

    // -------------------------------------------------------------- reply flow

    /** A persona chip: opens the composer, or resumes the suspended session. */
    private fun startReply(templateId: String) {
        if (isSecureField) return
        val template = resolveTemplate(templateId) ?: return
        // The word being typed in the chat stays exactly as typed.
        autocorrect.endWord()
        polish.dismiss()
        selectedTemplateId = templateId
        scope.launch(Dispatchers.IO) { services.settings.lastTemplateId = templateId }

        val resuming = replies.session != null && replies.isSuspended
        // The message: a selection in the field, else what the user copied.
        // Opening never generates - it only shows the composer.
        val pending = panels.openReply(template) { readCopied(currentInputConnection) }
        val opened = replies.session
        if (pending != null && opened != null) {
            readLater(pending) { late ->
                panels.lateSource(opened, late, replacing = false)
                if (replies.session === opened) offerTypedSource(lateRead = true)
            }
        }
        if (resuming) {
            // Back to the instruction from a number field: letters, not its pad.
            if (plane.isPad) plane = KeyboardPlane.LETTERS
            refreshAutoShift()
            return
        }
        focus = PanelFocus.INSTRUCTION
        sourceExpanded = false
        plane = KeyboardPlane.LETTERS
        shift.reset()
        offerTypedSource()
        refreshAutoShift()
    }

    /**
     * "✨" on the persona row: a fresh Create panel. The clipboard is not read,
     * and a reply the user had put aside (persona row over a suspended
     * session) is dropped rather than carried over.
     */
    private fun startCompose() {
        if (isSecureField) return
        autocorrect.endWord()
        polish.dismiss()
        panels.openCreate()
        focus = PanelFocus.INSTRUCTION
        sourceExpanded = false
        plane = KeyboardPlane.LETTERS
        shift.reset()
        refreshAutoShift()
    }

    private fun resolveTemplate(id: String) =
        replies.configuration.template(id) ?: run {
            val loaded = services.configuration.current
            replies.configuration = loaded
            loaded.template(id)
        }

    /** Explicit Paste inside the composer: the clipboard, never the selection. */
    private fun pasteSource() {
        when (val result = readCopied(null)) {
            is ContextTextProvider.Result.Success -> {
                replies.replaceSource(result.context.text)
                foldSource()
            }
            is ContextTextProvider.Result.Failure -> {
                replies.showError(result.error, result.miss)
                offerTypedSource()
            }
            is ContextTextProvider.Result.Deferred -> {
                val session = replies.session ?: return
                readLater(result) { late ->
                    panels.lateSource(session, late, replacing = true)
                    if (replies.session === session) {
                        if (late is ContextTextProvider.Result.Success) foldSource() else offerTypedSource(lateRead = true)
                    }
                }
            }
        }
    }

    /** A message was pasted: the card folds away and typing goes back to the instruction. */
    private fun foldSource() {
        sourceExpanded = false
        if (focus != PanelFocus.SOURCE) return
        autocorrect.clear()
        focus = PanelFocus.INSTRUCTION
        refreshAutoShift()
    }

    /**
     * A read found nothing and the panel says so: the message card opens,
     * empty, with the caret in it, so the message can be typed instead. A
     * read that ended late leaves the caret with anyone already writing the
     * instruction.
     */
    private fun offerTypedSource(lateRead: Boolean = false) {
        val instruction = replies.session?.instruction ?: return
        if (!replies.offerTypedSource()) return
        sourceExpanded = true
        if (lateRead && instruction.text.isNotEmpty()) return
        autocorrect.clear()
        focus = PanelFocus.SOURCE
        polish.focusMoved(activeField)
        refreshAutoShift()
    }

    /**
     * The clipboard (or the field's selection, with [connection]) on the
     * user's tap. A paste that worked is noted for the setup screen - the
     * time, never the text.
     */
    private fun readCopied(connection: InputConnection?): ContextTextProvider.Result =
        contextProvider.acquire(this, connection, isSecureField).also(::notePaste)

    /**
     * Copied text that lives behind another app's provider, read off the main
     * thread; [then] gets the result on the main thread. The keys keep
     * working meanwhile.
     */
    private fun readLater(pending: ContextTextProvider.Result.Deferred, then: (ContextTextProvider.Result) -> Unit) {
        scope.launch {
            val late = withContext(Dispatchers.IO) {
                runCatching { pending.read() }.getOrElse {
                    ContextTextProvider.Result.Failure(AIReplyError.ClipboardUnavailable, ClipboardMiss.UNREADABLE)
                }
            }
            notePaste(late)
            then(late)
            refreshAutoShift()
        }
    }

    private fun notePaste(result: ContextTextProvider.Result) {
        val copied = result as? ContextTextProvider.Result.Success ?: return
        if (copied.context.source != ReplyContextSource.CLIPBOARD) return
        val now = System.currentTimeMillis()
        scope.launch(Dispatchers.IO) { services.deviceState.notePaste(now) }
    }

    private fun tapField(field: PanelFocus, offset: Int) {
        // The caret jumps: the word the strip was about is behind it.
        autocorrect.clear()
        compose.session?.let { created ->
            val stage = created.flow.stage
            when (field) {
                PanelFocus.INSTRUCTION -> {
                    if (stage != ReplyComposerFlow.Stage.Composing) return
                    focus = field
                    created.instruction.moveCursor(offset)
                }
                PanelFocus.DRAFT -> {
                    if (stage == ReplyComposerFlow.Stage.Result) compose.beginEditingForTyping()
                    if (compose.flow.stage != ReplyComposerFlow.Stage.Editing) return
                    focus = PanelFocus.DRAFT
                    created.draft.moveCursor(offset)
                }
                PanelFocus.SOURCE -> return
            }
            // A polish offer belongs to the instruction: it goes when typing moves elsewhere.
            polish.focusMoved(activeField)
            refreshAutoShift()
            return
        }
        val session = replies.session ?: return
        val stage = session.flow.stage
        when (field) {
            PanelFocus.SOURCE, PanelFocus.INSTRUCTION -> {
                if (stage != ReplyComposerFlow.Stage.Composing) return
                focus = field
                (if (field == PanelFocus.SOURCE) session.source else session.instruction).moveCursor(offset)
            }
            PanelFocus.DRAFT -> {
                // Tapping the reply means "let me change this": editable, with
                // the caret where the finger was.
                if (stage == ReplyComposerFlow.Stage.Result) replies.beginEditingForTyping()
                if (replies.flow.stage != ReplyComposerFlow.Stage.Editing) return
                focus = PanelFocus.DRAFT
                session.draft.moveCursor(offset)
            }
        }
        // Typing in the copied message or the reply: the instruction's polish offer goes.
        polish.focusMoved(activeField)
        refreshAutoShift()
    }

    /** Intents WRITE INTO THE INSTRUCTION: readable, editable, stackable. */
    private fun applyIntent(intent: QuickIntent) {
        if (!polish.acceptsSlotTap()) return
        val field = compose.session?.takeIf { it.flow.stage == ReplyComposerFlow.Stage.Composing }?.instruction
            ?: replies.session?.takeIf { it.flow.stage == ReplyComposerFlow.Stage.Composing }?.instruction
            ?: return
        val current = field.text.trim()
        val combined = if (current.isEmpty()) intent.phrase else "$current ${intent.phrase}"
        // Never cut: past the limit the panel says so and Reply / Write wait
        // until it is shortened - the same as for dictated words.
        field.set(combined)
        focus = PanelFocus.INSTRUCTION
        autocorrect.clear()
        fieldEdited(field)
        refreshAutoShift()
    }

    private fun closeComposer() {
        leaveFields()
        reports.close()
        panels.closeAll()
        focus = PanelFocus.INSTRUCTION
        sourceExpanded = false
        // Emoji typed into the panel; the app's field may take none.
        leaveEmojiIfRefused()
        refreshAutoShift()
    }

    /**
     * "Reply to copied" in Create: the copied message (read now, on this tap)
     * gets a reply by the last persona used, with the request written here as
     * its instruction. Nothing is generated until the user taps Reply.
     */
    private fun replyToCopied() {
        val configuration = replies.configuration.takeIf { it.visibleTemplates.isNotEmpty() }
            ?: services.configuration.current.also { replies.configuration = it }
        val template = KeyboardPanels.personaForCopied(configuration, selectedTemplateId ?: services.settings.lastTemplateId)
        leaveFields()
        // The clipboard only - a selection in the chat's field is the user's own draft.
        replyToCopied(template) { readCopied(null) }
    }

    private fun replyToCopied(template: ReplyTemplate?, acquire: () -> ContextTextProvider.Result) {
        val outcome = panels.replyToCopied(template, isSecureField, acquire)
        if (outcome is KeyboardPanels.CopiedReply.Reading) {
            // Create stays as it is until the text is read; then the same
            // step again, with the same request - if Create is still waiting.
            val created = compose.session
            readLater(outcome.read) { late ->
                if (compose.session === created && created != null) replyToCopied(template) { late }
            }
            return
        }
        if (outcome == KeyboardPanels.CopiedReply.Opened && template != null) {
            selectedTemplateId = template.id
            scope.launch(Dispatchers.IO) { services.settings.lastTemplateId = template.id }
            focus = PanelFocus.INSTRUCTION
            sourceExpanded = false
            plane = KeyboardPlane.LETTERS
            shift.reset()
        }
        refreshAutoShift()
    }

    /**
     * The one place a reply reaches the host application: exactly the text on
     * screen, edits included. Nothing is ever sent.
     */
    private fun insertReply() {
        val hostHasText = hostField.appearsToHaveText()
        val decision = if (compose.isActive) compose.requestInsert(hostHasText) else replies.requestInsert(hostHasText)
        when (decision) {
            is ReplyComposerFlow.InsertDecision.Insert -> {
                hostField.commitText(decision.text)
                finishInsert()
            }
            // The composer now asks Replace / Add / Cancel.
            ReplyComposerFlow.InsertDecision.AskAboutExistingText -> Unit
            ReplyComposerFlow.InsertDecision.NothingToInsert -> Unit
        }
    }

    private fun resolveConflict(choice: ReplyComposerFlow.ConflictChoice) {
        val resolution = if (compose.isActive) compose.resolveConflict(choice) else replies.resolveConflict(choice)
        when (resolution) {
            is ReplyComposerFlow.ConflictResolution.Replace -> {
                hostField.batch {
                    hostField.clear()
                    hostField.commitText(resolution.text)
                }
                finishInsert()
            }
            is ReplyComposerFlow.ConflictResolution.Append -> {
                hostField.batch {
                    hostField.moveCaretToEnd()
                    hostField.commitText(hostField.separatorForAppend() + resolution.text)
                }
                finishInsert()
            }
            // Back to the reply exactly as it was.
            ReplyComposerFlow.ConflictResolution.Cancelled -> Unit
        }
    }

    private fun finishInsert() {
        ReplyLog.event { "reply inserted" }
        closeComposer()
    }

    // ------------------------------------------------------------------ voice

    /** The microphone permission, asked for through the transparent activity. */
    private val microphone = object : MicAccess {
        override fun isGranted(): Boolean = MicPermission.isGranted(this@ReplyKeyboardService)

        /** The collector starts BEFORE the dialog: the answer has no replay, and a fast one would be lost. */
        override suspend fun request(): MicPermission.Outcome? = coroutineScope {
            val answer = async(start = CoroutineStart.UNDISPATCHED) { MicPermission.results.first() }
            if (MicPermission.request(this@ReplyKeyboardService)) {
                answer.await()
            } else {
                answer.cancel()
                null
            }
        }

        override fun openSettings() = KeyboardStatus.openAppSettings(this@ReplyKeyboardService)
    }

    /** Dictated words landed in [field], or Undo took them out: the strip and any polish offer were about the old text. */
    private fun dictationInserted(field: KeyboardTextFieldState) {
        autocorrect.clear()
        polish.dismiss()
        // Not "by the user" for the polish: voice input sends nothing anywhere.
        fieldEdited(field, byUser = false)
        if (field === replies.session?.instruction) focus = PanelFocus.INSTRUCTION
        refreshAutoShift()
    }

    /** The mic in either panel: records the instruction. The strip and a polish offer step aside. */
    private fun startPanelDictation() {
        leaveFields()
        panels.microphoneTapped()
        refreshAutoShift()
    }

    /** 🎙 on the persona row: records for the app's field, which gets the words at its caret. */
    private fun startHostDictation() {
        val info = hostField.editorInfo ?: return
        if (isSecureField || !hostTakesVoice || isComposing) return
        // The word being typed stays exactly as typed; the words go in after it.
        autocorrect.endWord()
        polish.dismiss()
        dictation.start(
            DictationTarget.Host(HostVoiceTarget(hostInput, info.packageName)),
            RecognitionLanguage.hints(language, enabledLanguages)
        )
    }

    /**
     * The app's field a recording was made for. Its words go in by themselves
     * only while the keyboard is on screen over that very input ([input]);
     * a field id says little - WebView and Compose give every field the same
     * one - so the input's identity is what counts. Elsewhere in the same app
     * they wait for an explicit Insert; in another app they are dropped.
     */
    private inner class HostVoiceTarget(private val input: Int, private val packageName: String?) : HostDictation {
        override val isLive: Boolean
            get() = keyboardVisible && !isComposing && currentInputConnection != null && hostInput == input

        override val isSameApp: Boolean
            get() = hostField.editorInfo?.packageName == packageName && !isSecureField

        override fun insert(text: String): Boolean {
            if (!keyboardVisible || isComposing || isSecureField || currentInputConnection == null) return false
            autocorrect.endWord()
            val placement = DictationInsertion.place(
                before = hostField.textBeforeCursor(AUTOSHIFT_WINDOW),
                after = hostField.textAfterCursor(1),
                heard = text
            ) ?: return false
            hostField.commitText(placement.text)
            refreshAutoShift()
            return true
        }
    }

    /** The app asked keyboards for no voice key (Google's long-standing private option). */
    private fun refusesMicrophone(info: EditorInfo?): Boolean {
        val options = info?.privateImeOptions ?: return false
        return options.split(',', ';', ' ').any { it == "nm" || it.endsWith("noMicrophoneKey") }
    }

    /** What the voice controls draw; the time and the loudness are read only where they are drawn. */
    private fun voiceUi(): VoiceUi = VoiceUi(
        phase = dictation.phase,
        message = dictation.message,
        maxMs = dictation.maxRecordingMs,
        limitReached = dictation.limitReached,
        canPause = dictation.canPause,
        canResume = dictation.canResume,
        canFinish = dictation.canFinish,
        canUndo = dictation.canUndo,
        showsControls = dictation.showsControls,
        meter = voiceMeter,
        pendingText = dictation.pendingText,
        offered = voiceOffered
    )

    private val voiceMeter = object : VoiceMeter {
        override val capturedMs: Long get() = dictation.capturedMs
        override val level: Float get() = dictation.level
    }

    /** A tick at 10 and 5 seconds left and at the limit, and the screen reader's sentence. */
    private fun voiceEvent(event: DictationEvent) {
        if (event is DictationEvent.TimeLeft) feedback.onVoiceTimeLeft(inputView, atLimit = event.secondsLeft == 0)
        announce(event)
    }

    /**
     * Tells a screen reader what the microphone did. Only while one is on, and
     * never the words recognised.
     */
    private fun announce(event: DictationEvent) {
        val view = inputView ?: return
        val manager = getSystemService(ACCESSIBILITY_SERVICE) as? AccessibilityManager ?: return
        if (!manager.isEnabled) return
        val strings = announcementStrings?.takeIf { it.first == uiLanguage }?.second
            ?: services.strings(uiLanguage).also { announcementStrings = uiLanguage to it }
        val seconds = VoiceStatusText.seconds(dictation.maxRecordingMs)
        val text = when (event) {
            DictationEvent.Recording ->
                "${strings[R.string.voice_rec_recording]}. ${strings.get(R.string.voice_rec_limit_full, seconds)}"
            DictationEvent.Paused -> strings[R.string.voice_rec_paused]
            DictationEvent.Recognizing -> strings[R.string.voice_rec_recognizing]
            DictationEvent.Inserted -> strings[R.string.voice_rec_added]
            DictationEvent.Cancelled -> strings[R.string.voice_kb_stopped]
            is DictationEvent.TimeLeft ->
                if (event.secondsLeft == 0) strings[R.string.voice_rec_limit_reached] else strings.get(R.string.voice_rec_left, event.secondsLeft)
            is DictationEvent.Message -> strings.text(VoiceStatusText.message(event.message))
        }
        view.announceForAccessibility(text)
    }

    private val voiceDirectory: File get() = File(cacheDir, BackendEnvironment.current.storageName("voice"))

    // ----------------------------------------------------------- configuration

    /**
     * Profile and templates are read once per appearance, off the main
     * thread, never during a key press.
     */
    private fun loadConfigurationIfNeeded() {
        val now = SystemClock.uptimeMillis()
        if (now - configurationLoadedAt < CONFIG_RELOAD_MS) return
        configurationLoadedAt = now
        scope.launch {
            val loaded = withContext(Dispatchers.IO) {
                services.configuration.reload()
                services.configuration.current
            }
            replies.configuration = loaded
            chips = loaded.visibleTemplates.map { template ->
                TemplateSummary(
                    id = template.id,
                    names = AppLanguage.entries.associate { language ->
                        language.code to TemplateNaming.displayName(services.localized(language), template)
                    }
                )
            }
        }
    }

    /** The server's character limits and features, and its legal versions, at most every few hours. */
    private fun refreshLimitsIfStale() {
        if (!AILimits.isStale() || !services.accountCredentials.isSignedIn) return
        scope.launch {
            val config = withContext(Dispatchers.IO) {
                runCatching { services.accountService.serverConfig() }.getOrNull()
            } ?: return@launch
            AILimits.apply(config)
            // New versions stop Reply and Write here until the app has them accepted.
            services.legalConsentStore.rememberConfig(config.legal ?: LegalConfigDto.PRODUCTION)
            reportsEnabled = AILimits.features.aiReports
            voiceOffered = services.voiceTranscriber.isOffered
        }
    }

    private fun cachedChips(): List<TemplateSummary> =
        services.settings.templateSummaries
            ?: ReplyConfiguration.INITIAL.visibleTemplates.map { template ->
                TemplateSummary(
                    id = template.id,
                    names = AppLanguage.entries.associate { language ->
                        language.code to TemplateNaming.displayName(services.localized(language), template)
                    }
                )
            }

    /** Picks up what the user changed in the app while the keyboard was away. */
    private fun refreshSettings() {
        val language = services.settings.effectiveAppLanguage
        if (language != uiLanguage) {
            uiLanguage = language
            replies.uiLanguage = language
            compose.uiLanguage = language
            chips = cachedChips()
        }
        reportsEnabled = AILimits.features.aiReports
        voiceOffered = services.voiceTranscriber.isOffered
        feedback.hapticsEnabled = services.settings.keyboardHaptics
        smartCorrection = services.settings.smartCorrection
        enabledLanguages = services.settings.enabledKeyboardLanguages
        val stored = services.settings.keyboardLanguage
        if (stored != this.language) this.language = stored
        selectedTemplateId = services.settings.lastTemplateId
    }

    private fun quickIntents(strings: AppStrings): List<QuickIntent> = listOf(
        QuickIntent("agree", strings[R.string.kb_intent_agree], strings[R.string.kb_intent_agree_phrase]),
        QuickIntent("decline", strings[R.string.kb_intent_decline], strings[R.string.kb_intent_decline_phrase]),
        QuickIntent("details", strings[R.string.kb_intent_details], strings[R.string.kb_intent_details_phrase]),
        QuickIntent("brief", strings[R.string.kb_intent_brief], strings[R.string.kb_intent_brief_phrase]),
        QuickIntent("professional", strings[R.string.kb_intent_professional], strings[R.string.kb_intent_professional_phrase]),
        QuickIntent("friendly", strings[R.string.kb_intent_friendly], strings[R.string.kb_intent_friendly_phrase]),
        QuickIntent("thanks", strings[R.string.kb_intent_thanks], strings[R.string.kb_intent_thanks_phrase]),
        QuickIntent("reschedule", strings[R.string.kb_intent_reschedule], strings[R.string.kb_intent_reschedule_phrase])
    )

    /** Create's one-tap additions: occasions first, then tones. */
    private fun composeIntents(strings: AppStrings): List<QuickIntent> = listOf(
        QuickIntent("congratulate", strings[R.string.kb_compose_intent_congratulate], strings[R.string.kb_compose_intent_congratulate_phrase]),
        QuickIntent("short", strings[R.string.kb_compose_intent_short], strings[R.string.kb_compose_intent_short_phrase]),
        QuickIntent("formal", strings[R.string.kb_compose_intent_formal], strings[R.string.kb_compose_intent_formal_phrase]),
        QuickIntent("friendly", strings[R.string.kb_compose_intent_friendly], strings[R.string.kb_compose_intent_friendly_phrase]),
        QuickIntent("emoji", strings[R.string.kb_compose_intent_emoji], strings[R.string.kb_compose_intent_emoji_phrase]),
        QuickIntent("thanks", strings[R.string.kb_compose_intent_thanks], strings[R.string.kb_compose_intent_thanks_phrase]),
        QuickIntent("decline", strings[R.string.kb_compose_intent_decline], strings[R.string.kb_compose_intent_decline_phrase])
    )

    // -------------------------------------------------------- system keyboards

    private fun refreshGlobeKey() {
        val offered = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            shouldOfferSwitchingToNextInputMethod()
        } else {
            @Suppress("DEPRECATION")
            val token = window?.window?.attributes?.token
            val manager = getSystemService(INPUT_METHOD_SERVICE) as? InputMethodManager
            token != null && manager?.shouldOfferSwitchingToNextInputMethod(token) == true
        }
        // The key is ours to draw only where the system bar has no switch of its own.
        showsGlobeKey = offered && !systemBarSwitchesKeyboards()
    }

    /**
     * Button navigation always has the keyboard switch in the bar; gesture
     * navigation has it under the keyboard since Android 13. Before that a
     * gesture phone has none, and the keyboard must offer its own.
     */
    private fun systemBarSwitchesKeyboards(): Boolean {
        val gestures = android.provider.Settings.Secure.getInt(contentResolver, "navigation_mode", 0) == 2
        return !gestures || Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU
    }

    private fun switchToNextKeyboard() {
        autocorrect.endWord()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            switchToNextInputMethod(false)
        } else {
            @Suppress("DEPRECATION")
            val token = window?.window?.attributes?.token ?: return
            val manager = getSystemService(INPUT_METHOD_SERVICE) as? InputMethodManager
            manager?.switchToNextInputMethod(token, false)
        }
    }

    private fun showKeyboardPicker() {
        autocorrect.endWord()
        val manager = getSystemService(INPUT_METHOD_SERVICE) as? InputMethodManager
        runCatching { manager?.showInputMethodPicker() }
    }

    /**
     * The instruction polish: the account's endpoint, or in DEBUG builds the
     * canned stand-in under the developer switch that serves canned replies.
     */
    private fun polishService(): PolishService = PolishService(
        configuration = services.aiConfiguration,
        accountTransport = { baseUrl ->
            AccountPolishTransport(baseUrl, services.accountSession, BuildConfig.VERSION_NAME)
        },
        transportOverride = if (BuildConfig.DEBUG) {
            { if (services.settings.debugMockReplies) DebugPolishMock() else null }
        } else {
            null
        }
    )

    private companion object {
        const val CONFIG_RELOAD_MS = 1_000L
        /** Enough text to decide capitalization; each read crosses processes. */
        const val AUTOSHIFT_WINDOW = 48
    }
}
