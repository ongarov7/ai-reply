package kz.yerek.aireply.ui.common

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.LocalConfiguration

/**
 * A focused field can move to a different row when the window changes.
 * Focus itself hasn't changed, so the usual focus scroll won't run again.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun Modifier.keepEditorVisible(): Modifier {
    val requester = remember { BringIntoViewRequester() }
    var focused by remember { mutableStateOf(false) }
    if (focused) {
        val window = LocalConfiguration.current
        LaunchedEffect(window.screenWidthDp, window.screenHeightDp, window.densityDpi) {
            // Wait until the new column positions and scroll limits have been laid out.
            withFrameNanos { }
            requester.bringIntoView()
        }
    }
    return bringIntoViewRequester(requester).onFocusChanged { focused = it.hasFocus }
}
