package kz.yerek.aireply.ui.feature.inbox

import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.time.format.FormatStyle
import java.util.Locale

/** RFC 3339 timestamps are displayed in the device timezone, including DST. */
internal fun formatInboxTime(value: String, locale: Locale, zone: ZoneId = ZoneId.systemDefault()): String? =
    try {
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)
            .withLocale(locale)
            .withZone(zone)
            .format(Instant.parse(value))
    } catch (_: DateTimeParseException) {
        null
    }
