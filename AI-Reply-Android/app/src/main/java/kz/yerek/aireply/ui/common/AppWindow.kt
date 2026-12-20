package kz.yerek.aireply.ui.common

import android.app.Activity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker
import kotlinx.coroutines.flow.map

/** In tabletop posture the editor and its actions belong above the fold while typing. */
@Composable
internal fun AppWindow(activity: Activity, content: @Composable () -> Unit) {
    val fold by remember(activity) {
        WindowInfoTracker.getOrCreate(activity).windowLayoutInfo(activity).map { info ->
            info.displayFeatures.filterIsInstance<FoldingFeature>().firstOrNull { it.isSeparating }
        }
    }.collectAsStateWithLifecycle(initialValue = null)

    BoxWithConstraints(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        val feature = fold
        val bounds = feature?.bounds
        // Some devices describe a crease as a one-pixel occlusion. Keep
        // both halves usable for reading unless there is a physical gap.
        val occluded = feature?.occlusionType == FoldingFeature.OcclusionType.FULL &&
            bounds != null && minOf(bounds.width(), bounds.height()) > 1
        val density = LocalDensity.current
        val hingeInsets = when {
            bounds == null -> WindowInsets(0)
            feature.orientation == FoldingFeature.Orientation.HORIZONTAL &&
                bounds.top in 1 until constraints.maxHeight && bounds.width() == constraints.maxWidth &&
                (occluded || WindowInsets.ime.getBottom(density) > WindowInsets.navigationBars.getBottom(density)) ->
                WindowInsets(bottom = constraints.maxHeight - bounds.top)
            // A book with a continuous screen uses both columns. A physical gap
            // between separate displays must never run through an input field.
            occluded && feature.orientation == FoldingFeature.Orientation.VERTICAL &&
                bounds.left in 1 until constraints.maxWidth && bounds.height() == constraints.maxHeight ->
                WindowInsets(right = constraints.maxWidth - bounds.left)
            else -> WindowInsets(0)
        }
        // Consume the inset so children only add the part of a taller IME
        // extending above the hinge. Keep the same navigation tree throughout.
        val sides = WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)
        Box(Modifier.fillMaxSize().windowInsetsPadding(sides.union(hingeInsets))) { content() }
    }
}
