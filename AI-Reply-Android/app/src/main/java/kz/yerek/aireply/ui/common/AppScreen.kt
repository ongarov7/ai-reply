package kz.yerek.aireply.ui.common

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kz.yerek.aireply.R

/**
 * The frame every pushed screen shares: an inline title, an optional back
 * arrow, and a scrolling body on the page background.
 *
 * Inline rather than large-title, matching the iOS screens, all of which use
 * `.navigationBarTitleDisplayMode(.inline)`.
 *
 * Edge to edge: the bars' insets come through the Scaffold, and the body also
 * makes room for the on-screen keyboard, so a field near the bottom of a form
 * stays above it. A [bottomBar] (a screen's main action) sits on the
 * navigation bar, or on the keyboard while it is open.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AppScreen(
    title: String,
    onBack: (() -> Unit)? = null,
    actions: @Composable androidx.compose.foundation.layout.RowScope.() -> Unit = {},
    scrollable: Boolean = true,
    bottomBar: (@Composable () -> Unit)? = null,
    leadingIcon: (@Composable () -> Unit)? = null,
    content: @Composable (PaddingValues) -> Unit
) {
    // A short window with an IME can be smaller than the two bars combined.
    // Move the bars into the scroll, keeping the editor at the same call site.
    val height = LocalConfiguration.current.screenHeightDp.dp
    val scrollBars = scrollable && with(LocalDensity.current) {
        height - WindowInsets.ime.getBottom(this).toDp() < 280.dp * fontScale.coerceAtLeast(1f)
    }
    val header: @Composable () -> Unit = {
        TopAppBar(
            title = {
                Text(
                    title,
                    style = MaterialTheme.typography.titleLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            },
            navigationIcon = {
                if (leadingIcon != null) {
                    leadingIcon()
                } else if (onBack != null) {
                    IconButton(onClick = onBack) {
                        Icon(
                            Icons.AutoMirrored.Filled.ArrowBack,
                            contentDescription = stringResource(R.string.cd_back)
                        )
                    }
                }
            },
            actions = actions,
            colors = TopAppBarDefaults.topAppBarColors(
                containerColor = MaterialTheme.colorScheme.background,
                scrolledContainerColor = MaterialTheme.colorScheme.background,
                titleContentColor = MaterialTheme.colorScheme.onBackground
            )
        )
    }
    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { if (!scrollBars) header() },
        bottomBar = {
            if (!scrollBars && bottomBar != null) {
                Box(
                    modifier = Modifier
                        .background(MaterialTheme.colorScheme.background)
                        .windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))
                ) { bottomBar() }
            }
        }
    ) { padding ->
        if (scrollable) {
            Column(
                modifier = Modifier
                    .padding(padding)
                    .consumeWindowInsets(padding)
                    .imePadding()
                    .verticalScroll(rememberScrollState())
            ) {
                if (scrollBars) header()
                content(PaddingValues(0.dp))
                if (scrollBars) bottomBar?.invoke()
            }
        } else {
            content(padding)
        }
    }
}
