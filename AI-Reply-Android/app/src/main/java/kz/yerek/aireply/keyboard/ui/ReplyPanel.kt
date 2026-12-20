package kz.yerek.aireply.keyboard.ui

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.Cancel
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.ChevronLeft
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.ContentPaste
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MoreHoriz
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kz.yerek.aireply.R
import kz.yerek.aireply.ai.AIReplyService
import kz.yerek.aireply.ai.AIReportDraft
import kz.yerek.aireply.ai.AppStrings
import kz.yerek.aireply.core.text.codePointLength
import kz.yerek.aireply.domain.model.TemplateSummary
import kz.yerek.aireply.keyboard.KeyboardTheme
import kz.yerek.aireply.keyboard.autocorrect.Suggestion
import kz.yerek.aireply.keyboard.layout.Box as KeyBox
import kz.yerek.aireply.keyboard.layout.PersonaRowLayout
import kz.yerek.aireply.keyboard.layout.ResultActionsLayout
import kz.yerek.aireply.keyboard.reply.ReplyComposerFlow
import kz.yerek.aireply.keyboard.reply.ReplySession
import kz.yerek.aireply.ui.common.RelationshipIcons

/** Which of the composer's fields the keys are editing. */
enum class PanelFocus { SOURCE, INSTRUCTION, DRAFT }

/** A one-tap intent that writes into the instruction. */
data class QuickIntent(val id: String, val label: String, val phrase: String)

/** Everything the composer draws, gathered by the service. */
class ComposerModel(
    val personaName: String,
    val session: ReplySession,
    val focus: PanelFocus,
    val sourceExpanded: Boolean,
    val sourceLimit: Int,
    /** The instruction's character limit, from the server. */
    val instructionLimit: Int,
    /** Voice input for the instruction: idle, its controls, or what came of it. */
    val voice: VoiceUi,
    val intents: List<QuickIntent>,
    /** The tallest the reply field may be, from the screen the keyboard is on. */
    val maxFieldLines: Int,
    /** Suggestions and the polish chip, shown in the intents' place. */
    val assist: TypingAssist = TypingAssist.NONE,
    /** Lines of the voice line: fewer on a phone on its side. */
    val voiceLines: Int = 2,
    /** The server takes reports and a reply the model wrote is on screen: the flag shows. */
    val canReport: Boolean = false,
    /** The report being written about that reply; it takes the reply's place. */
    val report: AIReportDraft? = null,
    /** A short, wide window (a phone on its side): the limit notice is one row. */
    val compact: Boolean = false
)

class ComposerActions(
    /** Back to the persona row, session kept. */
    val onPersona: () -> Unit,
    /** Discard everything. */
    val onClose: () -> Unit,
    val onPaste: () -> Unit,
    val onToggleSource: () -> Unit,
    val onClearSource: () -> Unit,
    /** A tap inside a field: focus it, caret at [Int]. */
    val onFieldTap: (PanelFocus, Int) -> Unit,
    /** Reply, Stop or Try again. */
    val onPrimary: () -> Unit,
    val onIntent: (QuickIntent) -> Unit,
    val onBack: () -> Unit,
    /** Regenerate, or Stop while regenerating. */
    val onRegenerate: () -> Unit,
    val onEdit: () -> Unit,
    val onInsert: () -> Unit,
    val onPreviousVersion: () -> Unit,
    val onNextVersion: () -> Unit,
    val onConflict: (ReplyComposerFlow.ConflictChoice) -> Unit,
    /** The microphone: dictate the instruction. */
    val onMic: () -> Unit,
    val assist: TypingAssistActions,
    val report: ReportActions = ReportActions.NONE,
    /** Pause, Resume, Done, Cancel, Try again and Undo of a recording. */
    val voice: VoiceActions = VoiceActions.NONE,
    /** The replies are spent: AI Reply opens where more replies are. */
    val onOpenApp: () -> Unit = {}
)

// ----------------------------------------------------------------- persona row

/**
 * The strip above the keys while no reply is being written: "✨" (Create:
 * write a new message with AI) at the leading edge, then one chip per
 * persona, the last one used marked. [PersonaRowLayout] holds its geometry.
 *
 * ADAPTIVE: "✨" is pinned at the start, so it is never cut off or scrolled
 * away. The personas share the rest of the row - stretched evenly when they
 * fit, with tighter padding when space is short, and scrolling (with a fade at
 * the trailing edge, never a clipped label) only when even that does not fit.
 *
 * While a word is being typed and there is something to suggest, the word
 * suggestions take exactly the personas' place - "✨" stays where it is and
 * stays tappable, and the row keeps its height.
 *
 * 🎙 (voice input into the app's field) mirrors "✨" at the trailing edge,
 * where it is offered: never in a password field, never where the app asked
 * for no microphone.
 */
@Composable
fun PersonaRow(
    chips: List<TemplateSummary>,
    languageCode: String,
    selectedId: String?,
    notice: String?,
    theme: KeyboardTheme,
    strings: AppStrings,
    onSelect: (String) -> Unit,
    onCreate: () -> Unit,
    modifier: Modifier = Modifier,
    suggestions: List<Suggestion> = emptyList(),
    onPick: (Suggestion) -> Unit = {},
    /** 🎙 at the trailing edge: voice input into the app's field; null where it is not offered. */
    onMic: (() -> Unit)? = null
) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(PERSONA_ROW_HEIGHT)
            .padding(horizontal = PersonaRowLayout.SIDE_PADDING.dp),
        contentAlignment = Alignment.CenterStart
    ) {
        if (notice != null) {
            // A notice replaces the row rather than displacing it, so it never
            // moves the keys.
            Text(
                text = notice,
                color = theme.secondaryText,
                fontSize = 12.sp,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp)
            )
            return@Box
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            PersonaRowLayout.order(hasMic = onMic != null).forEachIndexed { index, slot ->
                if (index > 0) Spacer(Modifier.width(PersonaRowLayout.SLOT_GAP.dp))
                when (slot) {
                    PersonaRowLayout.Slot.MIC -> if (onMic != null) HostMicButton(strings, theme, onMic)
                    PersonaRowLayout.Slot.CREATE -> Row(
                        modifier = Modifier
                            .width(PersonaRowLayout.CREATE_WIDTH.dp)
                            .height(PERSONA_PILL_HEIGHT)
                            .clip(RoundedCornerShape(PersonaRowLayout.CREATE_RADIUS.dp))
                            .background(theme.letterKey)
                            .clickable(role = Role.Button, onClick = onCreate)
                            .semantics { contentDescription = strings[R.string.kb_compose_open] },
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Icon(Icons.Filled.AutoAwesome, contentDescription = null, tint = theme.accent, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(4.dp))
                        Text(strings[R.string.kb_ai_label], fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = theme.accent)
                    }
                    // Fades only when the strip comes or goes, never between keystrokes.
                    PersonaRowLayout.Slot.CHIPS -> Crossfade(
                        targetState = suggestions.isNotEmpty(),
                        animationSpec = tween(SUGGESTIONS_FADE_MS),
                        modifier = Modifier.weight(1f),
                        label = "suggestions"
                    ) { typing ->
                        if (typing) {
                            SuggestionStrip(suggestions, theme, strings, onPick, Modifier.fillMaxWidth().height(PERSONA_PILL_HEIGHT))
                        } else {
                            PersonaChips(
                                chips = chips,
                                languageCode = languageCode,
                                selectedId = selectedId,
                                theme = theme,
                                onSelect = onSelect
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PersonaChips(
    chips: List<TemplateSummary>,
    languageCode: String,
    selectedId: String?,
    theme: KeyboardTheme,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier
) {
    val scroll = rememberScrollState()
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val names = chips.map { it.names[languageCode] ?: it.id }
    // Built-ins carry their recipient's icon; a custom template has none.
    val icons = remember(chips) { chips.map { RelationshipIcons.forTemplateId(it.id) } }
    BoxWithConstraints(modifier) {
        // A little under the real width, so pixel rounding never leaves a
        // set that fits one pixel short of the edge (and fading for nothing).
        val available = maxWidth - 2.dp
        // Text widths, then the roomiest padding at which the whole set fits:
        // with the icons if it does, else without them, and only then scrolling.
        val fit = remember(names, icons, available, density) {
            val text = names.map { name ->
                with(density) {
                    measurer.measure(name, TextStyle(fontSize = 14.sp, fontWeight = FontWeight.Medium)).size.width.toDp().value
                }
            }
            PersonaRowLayout.chipFit(text, icons.map { it != null }, available.value)
        }
        Box(Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(scroll),
                horizontalArrangement = Arrangement.spacedBy(PersonaRowLayout.CHIP_GAP.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                chips.forEachIndexed { index, chip ->
                    val selected = chip.id == selectedId
                    val name = names[index]
                    val content = if (selected) Color.White else theme.primaryText
                    Row(
                        modifier = Modifier
                            .height(PERSONA_PILL_HEIGHT)
                            .width(fit.widths.getOrNull(index)?.dp ?: 64.dp)
                            .clip(RoundedCornerShape(PersonaRowLayout.CHIP_RADIUS.dp))
                            .background(if (selected) theme.accent else theme.letterKey)
                            .clickable(role = Role.Button) { onSelect(chip.id) }
                            .semantics { contentDescription = name },
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        val icon = icons[index]
                        if (fit.showsIcons && icon != null) {
                            Icon(icon, contentDescription = null, tint = content, modifier = Modifier.size(PersonaRowLayout.ICON_SIZE.dp))
                            Spacer(Modifier.width(PersonaRowLayout.ICON_GAP.dp))
                        }
                        Text(
                            text = name,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.Medium,
                            color = content,
                            maxLines = 1
                        )
                    }
                }
            }
            // Fades the chips out at the trailing edge while there is more to
            // scroll to. The scroll clips at the chips' own start, so nothing
            // ever slides under "✨".
            if (scroll.canScrollForward) {
                Box(
                    Modifier
                        .align(Alignment.CenterEnd)
                        .width(24.dp)
                        .height(PERSONA_PILL_HEIGHT)
                        .background(Brush.horizontalGradient(listOf(Color.Transparent, theme.background)))
                )
            }
        }
    }
}

// ------------------------------------------------------------------- composer

/**
 * The AI reply composer.
 *
 * COMPACT BY CONSTRUCTION: header, one field, one row of actions - about
 * 140dp while composing. Heights change on content EVENTS (a new version, a
 * stage change), never on a keystroke: the fields scroll instead of growing,
 * so the keys never move under the user's thumbs. The "field is not empty"
 * question takes the reply's place at the reply's height for the same reason.
 *
 * Capped from outside at the room above the keys ([modifier]) - a phone on
 * its side has little - the fields are what give way: they scroll.
 */
@Composable
fun ComposerPanel(
    model: ComposerModel,
    actions: ComposerActions,
    strings: AppStrings,
    theme: KeyboardTheme,
    modifier: Modifier = Modifier
) {
    val session = model.session
    val flow = session.flow
    val stage = flow.stage
    val generating = flow.isGenerating
    val composingLike = stage == ReplyComposerFlow.Stage.Composing ||
        flow.generationOrigin == ReplyComposerFlow.Origin.COMPOSING
    val errorMessage = noticeText(strings, flow.error, session.clipboardMiss)

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 5.dp, vertical = 3.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(theme.panelBackground)
            .padding(horizontal = 8.dp, vertical = 5.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            Header(model, actions, strings, theme, maxWidth)
        }

        if (model.sourceExpanded && !flow.isConflict) {
            SourceCard(model, actions, strings, theme, Modifier.weight(1f, fill = false))
        }

        model.report?.let { report ->
            ReportPanel(report, strings, theme, actions.report)
            return@Column
        }

        BoxWithConstraints(Modifier.fillMaxWidth().weight(1f, fill = false)) {
            val fieldHeight = draftFieldHeight(flow, maxWidth, model.maxFieldLines)
            when {
                flow.isConflict -> Box(
                    modifier = Modifier.fillMaxWidth().height(fieldHeight).padding(horizontal = 8.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = strings[R.string.kb_host_field_not_empty],
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        color = theme.primaryText,
                        textAlign = TextAlign.Center,
                        maxLines = 3
                    )
                }

                flow.showsReply -> KeyboardTextField(
                    state = session.draft,
                    placeholder = strings[R.string.kb_draft_title],
                    textStyle = TextStyle(fontSize = 16.sp, lineHeight = LINE_HEIGHT_SP.sp),
                    textColor = theme.primaryText,
                    placeholderColor = theme.secondaryText,
                    caretColor = theme.accent,
                    isActive = stage == ReplyComposerFlow.Stage.Editing,
                    onTap = { offset -> actions.onFieldTap(PanelFocus.DRAFT, offset) },
                    accessibilityLabel = strings[R.string.kb_draft_title],
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(fieldHeight)
                        .alpha(if (generating) 0.55f else 1f)
                        .fieldFrame(theme, focused = stage == ReplyComposerFlow.Stage.Editing)
                )

                else -> KeyboardTextField(
                    state = session.instruction,
                    placeholder = strings[R.string.kb_ask_placeholder],
                    textStyle = TextStyle(fontSize = 15.5.sp, lineHeight = 20.sp),
                    textColor = theme.primaryText,
                    placeholderColor = theme.secondaryText,
                    caretColor = theme.accent,
                    isActive = stage == ReplyComposerFlow.Stage.Composing && model.focus == PanelFocus.INSTRUCTION,
                    onTap = { offset -> actions.onFieldTap(PanelFocus.INSTRUCTION, offset) },
                    accessibilityLabel = strings[R.string.kb_ask_placeholder],
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(INSTRUCTION_HEIGHT)
                        .alpha(if (generating) 0.6f else 1f)
                        .fieldFrame(
                            theme,
                            focused = stage == ReplyComposerFlow.Stage.Composing && model.focus == PanelFocus.INSTRUCTION
                        )
                )
            }
        }

        PanelNotice(
            notice = noticeKind(flow, errorMessage),
            text = errorMessage,
            error = flow.error,
            compact = model.compact,
            strings = strings,
            theme = theme,
            onOpenApp = actions.onOpenApp
        )

        if (composingLike && !flow.isConflict && voiceLineShows(model.voice, session.instruction.text, model.instructionLimit)) {
            VoiceLine(
                voice = model.voice,
                instruction = session.instruction.text,
                limit = model.instructionLimit,
                actions = actions.voice,
                strings = strings,
                theme = theme,
                lines = model.voiceLines
            )
        }

        when {
            flow.isConflict -> ConflictRow(actions.onConflict, strings, theme)
            flow.showsReply -> ResultRow(
                flow = flow,
                draftText = model.session.draft.text,
                strings = strings,
                theme = theme,
                backDescription = strings[R.string.kb_back],
                onBack = actions.onBack,
                onRegenerate = actions.onRegenerate,
                onEdit = actions.onEdit,
                onPreviousVersion = actions.onPreviousVersion,
                onNextVersion = actions.onNextVersion,
                onInsert = actions.onInsert
            )
            // A recording's controls take the row: Reply waits for the words.
            model.voice.showsControls && stage == ReplyComposerFlow.Stage.Composing ->
                PanelVoiceControls(model.voice, actions.voice, strings, theme)
            // "Copy a message first" and spent replies are not a failed request: Reply stays Reply.
            else -> ComposingRow(model, actions, strings, theme, failed = errorMessage != null && flow.error?.offersRetry == true)
        }
    }
}

/**
 * Height of the reply field: the current version's lines, between two and
 * [maxLines], measured when the VERSION changes - not on every keystroke.
 */
@Composable
internal fun draftFieldHeight(flow: ReplyComposerFlow, width: Dp, maxLines: Int, minLines: Int = 2): Dp {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val drafts = flow.drafts
    val lines = remember(drafts.index, drafts.count, drafts.current?.generated, width, density) {
        val innerWidth = with(density) { (width - 16.dp).roundToPx() }.coerceAtLeast(1)
        val text = flow.draftText.ifEmpty { " " }
        measurer.measure(
            text,
            TextStyle(fontSize = 16.sp, lineHeight = LINE_HEIGHT_SP.sp),
            constraints = Constraints(maxWidth = innerWidth)
        ).lineCount
    }
    val shown = lines.coerceIn(minLines, maxLines.coerceAtLeast(minLines))
    return (shown * LINE_HEIGHT_DP + 16).dp
}

internal fun Modifier.fieldFrame(theme: KeyboardTheme, focused: Boolean): Modifier = this
    .clip(RoundedCornerShape(9.dp))
    .background(theme.fieldBackground)
    .border(1.dp, if (focused) theme.fieldBorderFocused else theme.fieldBorder, RoundedCornerShape(9.dp))

// --------------------------------------------------------------------- header

@Composable
private fun Header(model: ComposerModel, actions: ComposerActions, strings: AppStrings, theme: KeyboardTheme, width: Dp) {
    val flow = model.session.flow
    val source = model.session.source.text.trim()
    val hasSource = source.isNotEmpty()
    val count = AIReplyService.characterCount(model.session.source.text)
    val overLimit = count > model.sourceLimit
    // Leave the source at least 48dp to tap, even with a long custom name,
    // the report flag (32dp) and Close (34dp) on a narrow cover display.
    val available = width - 48.dp - 6.dp - 34.dp - if (model.canReport) 32.dp else 0.dp
    val fullCounter = 84.dp * LocalDensity.current.fontScale
    val counterWidth = if (hasSource) (available - 64.dp).coerceIn(0.dp, fullCounter) else 0.dp
    val personaWidth = (available - counterWidth).coerceIn(64.dp, 150.dp)

    Row(
        modifier = Modifier.fillMaxWidth().height(30.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Row(
            modifier = Modifier
                .height(28.dp)
                .widthIn(min = 64.dp, max = personaWidth)
                .clip(RoundedCornerShape(14.dp))
                .background(theme.fieldBackground)
                .clickable(enabled = !flow.isGenerating, role = Role.Button, onClick = actions.onPersona)
                .semantics { contentDescription = model.personaName }
                .padding(start = 11.dp, end = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(3.dp)
        ) {
            Text(
                text = model.personaName,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                color = theme.primaryText,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false)
            )
            Icon(Icons.Filled.ExpandMore, null, tint = theme.primaryText, modifier = Modifier.size(16.dp))
        }

        Spacer(Modifier.width(6.dp))

        if (!model.sourceExpanded || flow.isConflict) {
            // After a read that found nothing, the card opens to be typed into instead.
            val typingOffered = model.session.typingOffered
            val emptyAction = strings[if (typingOffered) R.string.kb_type_source_message else R.string.kb_paste_message]
            val preview = if (hasSource) source.lines().joinToString(" ") else emptyAction
            Row(
                modifier = Modifier
                    .weight(1f)
                    .height(26.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(theme.quoteBackground)
                    .clickable(enabled = !flow.isGenerating && !flow.isConflict, role = Role.Button) {
                        if (hasSource || typingOffered) actions.onToggleSource() else actions.onPaste()
                    }
                    .semantics {
                        contentDescription = if (hasSource) {
                            "${strings[R.string.kb_copied_message]}: $preview"
                        } else {
                            emptyAction
                        }
                    }
                    .padding(start = 8.dp, end = 6.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = preview,
                    fontSize = 13.sp,
                    fontWeight = if (hasSource) FontWeight.Normal else FontWeight.Medium,
                    color = theme.quoteText,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Icon(
                    when {
                        hasSource -> Icons.Filled.ExpandMore
                        typingOffered -> Icons.Filled.Edit
                        else -> Icons.Filled.ContentPaste
                    },
                    null,
                    tint = theme.secondaryText,
                    modifier = Modifier.size(14.dp)
                )
            }
        } else {
            Spacer(Modifier.weight(1f))
        }

        if (model.canReport) {
            Spacer(Modifier.width(4.dp))
            ReportFlag(open = model.report != null, strings = strings, theme = theme, onClick = actions.report.onToggle)
        }

        if (hasSource) {
            Text(
                text = if (counterWidth < fullCounter) "$count/${model.sourceLimit}" else "$count / ${model.sourceLimit}",
                fontSize = 11.sp,
                fontFamily = FontFamily.Monospace,
                color = if (overLimit) theme.destructive else theme.secondaryText,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .widthIn(max = counterWidth)
                    .padding(start = 6.dp)
                    .semantics { contentDescription = strings.get(R.string.kb_character_count, count, model.sourceLimit) }
            )
        }

        Spacer(Modifier.width(6.dp))
        CircleIcon(
            icon = Icons.Filled.Close,
            description = strings[R.string.kb_close],
            theme = theme,
            size = 28.dp,
            iconSize = 15.dp,
            onClick = actions.onClose
        )
    }
}

@Composable
private fun SourceCard(
    model: ComposerModel,
    actions: ComposerActions,
    strings: AppStrings,
    theme: KeyboardTheme,
    modifier: Modifier = Modifier
) {
    val flow = model.session.flow
    val composing = flow.stage == ReplyComposerFlow.Stage.Composing
    val lines = if (flow.showsReply) 3 else 4
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(max = (lines * 19 + 12).dp)
            .clip(RoundedCornerShape(9.dp))
            .background(theme.quoteBackground)
            .padding(start = 8.dp, top = 4.dp, bottom = 4.dp, end = 2.dp)
    ) {
        Box(
            Modifier
                .padding(vertical = 4.dp)
                .width(3.dp)
                .height((lines * 19).dp)
                .clip(RoundedCornerShape(2.dp))
                .background(theme.accent.copy(alpha = 0.75f))
        )
        KeyboardTextField(
            state = model.session.source,
            placeholder = strings[if (model.session.typingOffered) R.string.kb_type_source_message else R.string.kb_err_no_source],
            textStyle = TextStyle(fontSize = 14.sp, lineHeight = 19.sp),
            textColor = theme.quoteText,
            placeholderColor = theme.secondaryText,
            caretColor = theme.accent,
            isActive = composing && model.focus == PanelFocus.SOURCE,
            onTap = { offset -> actions.onFieldTap(PanelFocus.SOURCE, offset) },
            accessibilityLabel = strings[R.string.kb_copied_message],
            contentPadding = 4.dp,
            modifier = Modifier.weight(1f).height((lines * 19 + 8).dp)
        )
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            CircleIcon(Icons.Filled.ExpandLess, strings[R.string.kb_hide_full_message], theme, 26.dp, 16.dp, onClick = actions.onToggleSource)
            if (composing) {
                CircleIcon(Icons.Filled.ContentPaste, strings[R.string.kb_paste_message], theme, 26.dp, 14.dp, onClick = actions.onPaste)
            }
            if (composing && model.session.source.text.isNotBlank()) {
                CircleIcon(
                    Icons.Filled.Cancel, strings[R.string.kb_clear_source], theme, 26.dp, 16.dp,
                    filled = false, onClick = actions.onClearSource
                )
            }
        }
    }
}

// ----------------------------------------------------------------- bottom rows

@Composable
private fun ComposingRow(
    model: ComposerModel,
    actions: ComposerActions,
    strings: AppStrings,
    theme: KeyboardTheme,
    failed: Boolean
) {
    val flow = model.session.flow
    val generating = flow.isGenerating
    val hasSource = model.session.source.text.isNotBlank()
    val overLimit = AIReplyService.characterCount(model.session.source.text) > model.sourceLimit
    // An instruction past its limit (dictated words are never cut) waits to be shortened.
    val instructionOver = model.session.instruction.text.codePointLength() > model.instructionLimit
    val canGenerate = !generating && hasSource && !overLimit && !instructionOver && !model.voice.showsControls

    Row(
        modifier = Modifier.fillMaxWidth().height(ROW_HEIGHT),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        if (overLimit && !generating) {
            // Use the existing intent slot: the pasted text stays intact and
            // the keyboard's height does not change at the length boundary.
            Text(
                text = strings.get(R.string.kb_copied_message_too_long, model.sourceLimit),
                fontSize = 10.5.sp,
                lineHeight = 13.sp,
                fontWeight = FontWeight.Medium,
                color = theme.destructive,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
        } else {
            IntentSlot(
                intents = model.intents,
                enabled = flow.stage == ReplyComposerFlow.Stage.Composing,
                assist = model.assist,
                assistActions = actions.assist,
                strings = strings,
                theme = theme,
                onIntent = actions.onIntent,
                modifier = Modifier.weight(1f)
            )
        }
        if (model.voice.offered) MicButton(strings, theme, enabled = !generating, onClick = actions.onMic)
        PrimaryActionPill(
            label = when {
                generating -> strings[R.string.kb_stop]
                failed -> strings[R.string.kb_retry]
                else -> strings[R.string.kb_generate]
            },
            enabled = canGenerate || generating,
            busy = generating,
            theme = theme,
            minimum = 104.dp,
            onClick = actions.onPrimary
        )
    }
}

/** Keep the mic and an intent plus its pager reachable beside Write or Reply. */
@Composable
internal fun PrimaryActionPill(
    label: String,
    enabled: Boolean,
    busy: Boolean,
    theme: KeyboardTheme,
    minimum: Dp,
    icon: ImageVector? = null,
    onClick: () -> Unit
) {
    BoxWithConstraints {
        // The row has already measured the microphone. The remaining width
        // belongs to this pill and the flexible intent/suggestion slot.
        val narrow = maxWidth < 280.dp
        val maximum = (maxWidth - 108.dp).coerceAtLeast(minimum)
        ActionPill(
            label, enabled, theme, Modifier.widthIn(min = minimum, max = maximum),
            busy = busy,
            icon = if (narrow) null else icon,
            horizontalPadding = if (narrow) 8.dp else PILL_PADDING.dp,
            onClick = onClick
        )
    }
}

/** Back, Regenerate, Edit, versions and Insert - for a reply and for Create alike. */
@Composable
internal fun ResultRow(
    flow: ReplyComposerFlow,
    draftText: String,
    strings: AppStrings,
    theme: KeyboardTheme,
    backDescription: String,
    onBack: () -> Unit,
    onRegenerate: () -> Unit,
    onEdit: () -> Unit,
    onPreviousVersion: () -> Unit,
    onNextVersion: () -> Unit,
    onInsert: () -> Unit
) {
    val stage = flow.stage
    val editing = stage == ReplyComposerFlow.Stage.Editing
    val regenerating = flow.generationOrigin == ReplyComposerFlow.Origin.RESULT
    val drafts = flow.drafts
    val canInsert = (stage == ReplyComposerFlow.Stage.Result || editing) && draftText.isNotBlank()

    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val regenerateTitle = strings[R.string.kb_another_reply]
    val insertTitle = strings[R.string.kb_insert]
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        // Measured with the normal title even while Stop is shown, so starting
        // or finishing a new version never moves the controls.
        val (layout, fitsTitle) = remember(maxWidth, regenerateTitle, insertTitle, density) {
            fun width(text: String, style: TextStyle) =
                with(density) { measurer.measure(text, style).size.width.toDp().value }
            val padding = PILL_PADDING * 2 + PILL_ROUNDING
            val regenerateWidth = width(regenerateTitle, TextStyle(fontSize = 14.sp, fontWeight = FontWeight.Medium)) +
                padding + PILL_ICON + PILL_ICON_GAP
            val positions = ResultActionsLayout.of(
                width = maxWidth.value,
                regenerateWidth = regenerateWidth,
                insertWidth = width(insertTitle, TextStyle(fontSize = 15.sp, fontWeight = FontWeight.SemiBold)) + padding
            )
            positions to (positions.regenerate.width + 0.01f >= regenerateWidth)
        }
        val target = ResultActionsLayout.TARGET.dp
        fun Modifier.at(box: KeyBox) = this.offset(box.left.dp, box.top.dp).size(box.width.dp, box.height.dp)
        Box(Modifier.fillMaxWidth().height(layout.height.dp)) {
            CircleIcon(
                Icons.AutoMirrored.Filled.ArrowBack, backDescription, theme, size = target,
                modifier = Modifier.at(layout.back), onClick = onBack
            )
            ActionPill(
                label = when {
                    regenerating -> strings[R.string.kb_stop]
                    fitsTitle -> regenerateTitle
                    else -> strings[R.string.kb_another_reply_compact]
                },
                enabled = stage == ReplyComposerFlow.Stage.Result || editing || regenerating,
                theme = theme,
                modifier = Modifier.at(layout.regenerate).semantics {
                    contentDescription = strings[if (regenerating) R.string.kb_stop else R.string.kb_another_reply]
                },
                quiet = true,
                busy = regenerating,
                icon = if (regenerating) null else Icons.Filled.Refresh,
                height = target,
                fontSize = 14.sp,
                fontWeight = FontWeight.Medium,
                onClick = onRegenerate
            )
            CircleIcon(
                icon = if (editing) Icons.Filled.Check else Icons.Filled.Edit,
                description = if (editing) strings[R.string.kb_done_editing] else strings[R.string.kb_edit_reply],
                theme = theme, size = target, selected = editing,
                enabled = stage == ReplyComposerFlow.Stage.Result || editing,
                modifier = Modifier.at(layout.edit), onClick = onEdit
            )
            if (drafts.count > 1) {
                CircleIcon(
                    Icons.Filled.ChevronLeft, strings[R.string.kb_previous_version], theme, target, 20.dp,
                    filled = false, enabled = drafts.canSelectPrevious && !flow.isGenerating,
                    modifier = Modifier.at(layout.previous), onClick = onPreviousVersion
                )
                Box(Modifier.at(layout.version), contentAlignment = Alignment.Center) {
                    Text(
                        text = "${drafts.position}/${drafts.count}", fontSize = 12.sp, fontWeight = FontWeight.SemiBold,
                        color = theme.secondaryText,
                        modifier = Modifier.semantics {
                            contentDescription = strings.get(R.string.kb_version_position, drafts.position, drafts.count)
                        }
                    )
                }
                CircleIcon(
                    Icons.Filled.ChevronRight, strings[R.string.kb_next_version], theme, target, 20.dp,
                    filled = false, enabled = drafts.canSelectNext && !flow.isGenerating,
                    modifier = Modifier.at(layout.next), onClick = onNextVersion
                )
            }
            ActionPill(
                label = insertTitle,
                enabled = canInsert,
                theme = theme,
                modifier = Modifier.at(layout.insert),
                height = target,
                onClick = onInsert
            )
        }
    }
}

@Composable
internal fun ConflictRow(
    onConflict: (ReplyComposerFlow.ConflictChoice) -> Unit,
    strings: AppStrings,
    theme: KeyboardTheme
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val narrow = maxWidth < 324.dp
        Row(
            modifier = Modifier.fillMaxWidth().height(ROW_HEIGHT),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            listOf(
                R.string.kb_replace_existing to ReplyComposerFlow.ConflictChoice.REPLACE,
                R.string.kb_append_existing to ReplyComposerFlow.ConflictChoice.APPEND,
                R.string.kb_keep_typing to ReplyComposerFlow.ConflictChoice.CANCEL
            ).forEach { (label, choice) ->
                ActionPill(
                    strings[label], true, theme, Modifier.weight(1f),
                    quiet = choice == ReplyComposerFlow.ConflictChoice.CANCEL,
                    fontSize = if (narrow) 13.sp else 15.sp,
                    horizontalPadding = if (narrow) 4.dp else PILL_PADDING.dp
                ) { onConflict(choice) }
            }
        }
    }
}

// -------------------------------------------------------------------- intents

/**
 * Show whole pills and page through the rest with "…". If even one full
 * label would not fit alongside "…", shorten that label so every action is
 * still reachable.
 */
@Composable
internal fun IntentRow(
    intents: List<QuickIntent>,
    enabled: Boolean,
    theme: KeyboardTheme,
    moreLabel: String,
    onIntent: (QuickIntent) -> Unit,
    modifier: Modifier = Modifier
) {
    if (intents.isEmpty()) {
        Spacer(modifier)
        return
    }
    var start by remember(intents) { mutableIntStateOf(0) }
    val pager = remember { IntentPager() }
    val ordered = intents.indices.map { intents[(it + start) % intents.size] }

    Layout(
        modifier = modifier.alpha(if (enabled) 1f else 0.45f),
        content = {
            ordered.forEach { intent ->
                Box(
                    modifier = Modifier
                        .height(28.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .background(theme.fieldBackground)
                        .clickable(enabled = enabled, role = Role.Button) { onIntent(intent) }
                        .padding(horizontal = 11.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        intent.label, fontSize = 12.5.sp, fontWeight = FontWeight.Medium,
                        color = theme.primaryText, maxLines = 1, overflow = TextOverflow.Ellipsis
                    )
                }
            }
            CircleIcon(
                Icons.Filled.MoreHoriz, moreLabel, theme, 28.dp, 16.dp, enabled = enabled
            ) {
                start = (start + pager.shown.coerceAtLeast(1)) % intents.size
            }
        }
    ) { measurables, constraints ->
        val gap = 6.dp.roundToPx()
        val loose = Constraints(maxWidth = constraints.maxWidth, maxHeight = constraints.maxHeight)
        val more = measurables.last().measure(loose)
        val pills = measurables.dropLast(1).mapIndexed { index, pill ->
            val maxWidth = if (index == 0 && intents.size > 1) {
                (loose.maxWidth - gap - more.width).coerceAtLeast(0)
            } else loose.maxWidth
            pill.measure(loose.copy(maxWidth = maxWidth))
        }
        val width = constraints.maxWidth

        var used = 0
        var shown = 0
        for ((index, pill) in pills.withIndex()) {
            val remaining = pills.size - index - 1
            val need = (if (shown > 0) gap else 0) + pill.width
            val reserve = if (remaining > 0) gap + more.width else 0
            if (used + need + reserve > width) break
            used += need
            shown++
        }
        pager.shown = shown
        val showsMore = shown < pills.size
        val height = maxOf(more.height, pills.maxOf { it.height }).coerceAtMost(constraints.maxHeight)
        layout(width, height) {
            var x = 0
            pills.take(shown).forEach { pill ->
                pill.placeRelative(x, (height - pill.height) / 2)
                x += pill.width + gap
            }
            if (showsMore) more.placeRelative(x, (height - more.height) / 2)
        }
    }
}

/** How many intents the last layout fitted, for "…" to page past them. */
private class IntentPager {
    var shown = 0
}

// -------------------------------------------------------------------- pieces

@Composable
internal fun ActionPill(
    label: String,
    enabled: Boolean,
    theme: KeyboardTheme,
    modifier: Modifier = Modifier,
    quiet: Boolean = false,
    busy: Boolean = false,
    icon: ImageVector? = null,
    height: Dp = 32.dp,
    fontSize: TextUnit = 15.sp,
    fontWeight: FontWeight = FontWeight.SemiBold,
    horizontalPadding: Dp = PILL_PADDING.dp,
    onClick: () -> Unit
) {
    val background = when {
        quiet -> theme.fieldBackground
        enabled -> theme.accent
        else -> theme.accent.copy(alpha = 0.35f)
    }
    Row(
        modifier = modifier
            .height(height)
            .clip(RoundedCornerShape(height / 2))
            .background(background)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = horizontalPadding),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically
    ) {
        if (busy) {
            CircularProgressIndicator(
                modifier = Modifier.size(14.dp),
                strokeWidth = 2.dp,
                color = if (quiet) theme.primaryText else Color.White
            )
            Spacer(Modifier.width(6.dp))
        } else if (icon != null) {
            Icon(icon, contentDescription = null, tint = if (quiet) theme.primaryText else Color.White, modifier = Modifier.size(PILL_ICON.dp))
            Spacer(Modifier.width(PILL_ICON_GAP.dp))
        }
        Text(
            text = label,
            fontSize = fontSize,
            fontWeight = fontWeight,
            color = if (quiet) theme.primaryText else Color.White,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

/**
 * A round icon button. Filled ones sit on a disc; [selected] is an accent
 * disc with a white glyph (Edit while editing); [busy] shows a spinner.
 */
@Composable
internal fun CircleIcon(
    icon: ImageVector,
    description: String,
    theme: KeyboardTheme,
    size: Dp = 34.dp,
    iconSize: Dp = 18.dp,
    filled: Boolean = true,
    selected: Boolean = false,
    busy: Boolean = false,
    enabled: Boolean = true,
    tint: Color? = null,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    val background = when {
        selected -> theme.accent
        filled -> theme.fieldBackground
        else -> Color.Transparent
    }
    val glyph = if (selected) Color.White else tint ?: theme.primaryText
    Box(
        modifier = modifier
            .size(size)
            .alpha(if (enabled) 1f else 0.35f)
            .clip(CircleShape)
            .background(background)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = description },
        contentAlignment = Alignment.Center
    ) {
        if (busy) {
            CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = glyph)
        } else {
            Icon(icon, contentDescription = null, tint = glyph, modifier = Modifier.size(iconSize))
        }
    }
}

/**
 * The microphone, the same in the reply composer and in Create: records the
 * instruction. While it records, the row turns into the recording's controls.
 */
@Composable
internal fun MicButton(
    strings: AppStrings,
    theme: KeyboardTheme,
    enabled: Boolean,
    onClick: () -> Unit
) {
    CircleIcon(
        icon = Icons.Filled.Mic,
        description = strings[R.string.voice_kb_start],
        theme = theme,
        size = 32.dp,
        iconSize = 18.dp,
        enabled = enabled,
        onClick = onClick
    )
}

/**
 * [lines] status lines, in sp so a large font never clips them, plus a little
 * headroom: a box exactly two lines tall rounds down a pixel and shows one.
 */
@Composable
internal fun voiceLineHeight(lines: Int): Dp =
    with(LocalDensity.current) { (lines * VOICE_LINE_SP).sp.toDp() } + VOICE_LINE_HEADROOM

val PERSONA_ROW_HEIGHT = PersonaRowLayout.HEIGHT.dp
internal val PERSONA_PILL_HEIGHT = PersonaRowLayout.PILL_HEIGHT.dp
internal val ROW_HEIGHT = 32.dp
private val INSTRUCTION_HEIGHT = 56.dp
internal const val LINE_HEIGHT_SP = 21
private const val LINE_HEIGHT_DP = 21
private const val SUGGESTIONS_FADE_MS = 120
private const val VOICE_LINE_SP = 14
private val VOICE_LINE_HEADROOM = 2.dp

/** An [ActionPill]'s inset on each side, its icon and the space after it. */
private const val PILL_PADDING = 14f
private const val PILL_ICON = 15f
private const val PILL_ICON_GAP = 5f

/** Each of those rounds to whole pixels on its own: a label planned exactly can come out a pixel short. */
private const val PILL_ROUNDING = 1f
