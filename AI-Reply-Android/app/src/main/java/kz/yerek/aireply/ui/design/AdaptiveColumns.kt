package kz.yerek.aireply.ui.design

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout as ComposeLayout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp

/** Leave room for the recipient cards and longer localized labels in each column. */
internal fun fitsTwoColumns(widthDp: Float, fontScale: Float): Boolean =
    widthDp >= 640f * fontScale.coerceAtLeast(1f) && fontScale <= 1.5f

/**
 * One scrolling form, arranged at measure time. Keeping both columns in
 * the same composition preserves the focused editor when a cover opens.
 */
@Composable
internal fun AdaptiveColumns(
    leading: @Composable ColumnScope.() -> Unit,
    trailing: @Composable ColumnScope.() -> Unit
) {
    val spacing = Arrangement.spacedBy(Spacing.xl)
    ComposeLayout(
        modifier = Modifier.fillMaxWidth().padding(vertical = Spacing.l),
        content = {
            Column(verticalArrangement = spacing, content = leading)
            Column(verticalArrangement = spacing, content = trailing)
        }
    ) { children, constraints ->
        val width = constraints.maxWidth
        val wide = fitsTwoColumns(width.toDp().value, fontScale)
        val gap = Spacing.xl.roundToPx()
        val margin = Spacing.l.roundToPx()
        val contentWidth = if (wide) {
            (minOf(width, 1080.dp.roundToPx()) - 2 * margin - gap) / 2
        } else {
            (minOf(width, Layout.readableWidth.roundToPx()) - 2 * margin).coerceAtLeast(0)
        }
        val column = Constraints.fixedWidth(contentWidth)
        val first = children[0].measure(column)
        val second = children[1].measure(column)
        val height = if (wide) maxOf(first.height, second.height) else first.height + gap + second.height
        layout(width, height) {
            val left = if (wide) (width - gap) / 2 - contentWidth else (width - contentWidth) / 2
            first.placeRelative(left, 0)
            if (wide) second.placeRelative(left + contentWidth + gap, 0)
            else second.placeRelative(left, first.height + gap)
        }
    }
}
