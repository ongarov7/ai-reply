package kz.yerek.aireply

import kz.yerek.aireply.core.lang.AppLanguage
import kz.yerek.aireply.ui.feature.setup.KeyboardTutorialAssets
import kz.yerek.aireply.ui.feature.setup.KeyboardTutorialClip
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import java.security.MessageDigest
import java.nio.ByteBuffer
import javax.xml.parsers.DocumentBuilderFactory

/** Verify the offline assets the tutorial catalog actually plays. */
class KeyboardTutorialAssetsTest {
    @Test
    fun `every tutorial has a distinct compact MP4 resource`() {
        val clips = AppLanguage.entries.flatMap(KeyboardTutorialAssets::clips)
        val hashes = clips.map { clip ->
            val bytes = clip.readAsset()
            assertTrue("${clip.resourceName} file size", bytes.size in 100_000 until 6_000_000)
            assertEquals("${clip.resourceName} MP4 signature", "ftyp", bytes.text(4, 4))
            MessageDigest.getInstance("SHA-256").digest(bytes).toList()
        }
        assertEquals("Each tutorial must use a different recording", clips.size, hashes.toSet().size)
        assertEquals(clips.size, clips.map(KeyboardTutorialClip::resource).toSet().size)
    }

    @Test
    fun `English Kazakh and Uzbek retain one silent portrait guide each`() {
        listOf(AppLanguage.ENGLISH, AppLanguage.KAZAKH, AppLanguage.UZBEK).forEach { language ->
            val clip = KeyboardTutorialAssets.clips(language).single()
            assertEquals("keyboard_setup_${language.code}", clip.resourceName)
            checkMovie(clip, withAudio = false, expectedDuration = 20.0..90.1)
        }
    }

    @Test
    fun `Russian tutorials are ordered and dictation includes sound`() {
        val clips = KeyboardTutorialAssets.clips(AppLanguage.RUSSIAN)
        assertEquals(
            listOf(R.string.tutorial_clip_connect, R.string.tutorial_clip_copy, R.string.tutorial_clip_reply, R.string.tutorial_clip_dictation),
            clips.map(KeyboardTutorialClip::title)
        )
        clips.forEach { clip ->
            checkMovie(clip, withAudio = clip.title == R.string.tutorial_clip_dictation, expectedDuration = 3.0..60.0)
        }
    }

    @Test
    fun `every guide and caption is explicitly translated in all four languages`() {
        fun strings(folder: String): Map<String, String> {
            val document = DocumentBuilderFactory.newInstance().newDocumentBuilder()
                .parse(File("src/main/res/$folder/strings_tutorials.xml"))
            val nodes = document.getElementsByTagName("string")
            return (0 until nodes.length).associate { index ->
                val element = nodes.item(index) as org.w3c.dom.Element
                element.getAttribute("name") to element.textContent.trim()
            }
        }
        val english = strings("values")
        listOf("ru", "kk", "uz").forEach { language ->
            val localized = strings("values-$language")
            assertEquals("$language guide is complete", english.keys, localized.keys)
            english.forEach { (key, value) ->
                assertTrue("$language $key is empty", localized.getValue(key).isNotBlank())
                assertTrue("$language $key uses English", localized.getValue(key) != value)
            }
        }
    }

    private fun KeyboardTutorialClip.readAsset(): ByteArray {
        val file = File("src/main/res/raw", "$resourceName.mp4")
        assertTrue("Missing ${file.name}", file.isFile)
        return file.readBytes()
    }

    private fun checkMovie(clip: KeyboardTutorialClip, withAudio: Boolean, expectedDuration: ClosedFloatingPointRange<Double>) {
        val bytes = clip.readAsset()
        val name = clip.resourceName
        val root = bytes.boxes(0, bytes.size)
        val movie = root.single { it.type == "moov" }
        assertTrue("$name fast start", movie.end <= root.single { it.type == "mdat" }.payload)
        val tracks = bytes.boxes(movie).filter { it.type == "trak" }
        val media = tracks.associateWith { track -> bytes.boxes(track).single { it.type == "mdia" } }
        val handlers = media.mapValues { (_, trackMedia) ->
            val handler = bytes.boxes(trackMedia).single { it.type == "hdlr" }
            bytes.text(handler.payload + 8, 4)
        }
        assertEquals("$name media tracks", if (withAudio) listOf("soun", "vide") else listOf("vide"), handlers.values.sorted())
        val track = handlers.entries.single { it.value == "vide" }.key
        val trackMedia = media.getValue(track)
        val mediaInfo = bytes.boxes(trackMedia).single { it.type == "minf" }
        val sampleTable = bytes.boxes(mediaInfo).single { it.type == "stbl" }
        val descriptions = bytes.boxes(sampleTable).single { it.type == "stsd" }
        assertTrue("$name AVC video", bytes.boxes(descriptions.payload + 8, descriptions.end).any { it.type == "avc1" })

        val header = bytes.boxes(track).single { it.type == "tkhd" }
        val width = bytes.uint32(header.end - 8) / 65_536.0
        val height = bytes.uint32(header.end - 4) / 65_536.0
        assertTrue("$name portrait dimensions", width >= 360 && height > width)
        val timing = bytes.boxes(trackMedia).single { it.type == "mdhd" }
        val version = bytes[timing.payload].toInt()
        val timescale = bytes.uint32(timing.payload + if (version == 1) 20 else 12)
        val duration = if (version == 1) ByteBuffer.wrap(bytes, timing.payload + 24, 8).long.toDouble()
            else bytes.uint32(timing.payload + 16).toDouble()
        val seconds = duration / timescale
        assertTrue("$name expected $expectedDuration seconds, got $seconds", seconds in expectedDuration)
    }

    private data class Box(val type: String, val payload: Int, val end: Int)

    private fun ByteArray.boxes(parent: Box): List<Box> = boxes(parent.payload, parent.end)

    /** Read container boundaries so random compressed bytes cannot be mistaken for audio metadata. */
    private fun ByteArray.boxes(start: Int, end: Int): List<Box> {
        val result = mutableListOf<Box>()
        var offset = start
        while (offset < end) {
            require(end - offset >= 8) { "Truncated MP4 box" }
            val size = uint32(offset).let { if (it == 0L) (end - offset).toLong() else it }
            require(size in 8L..(end - offset).toLong()) { "Invalid MP4 box size $size" }
            val next = offset + size.toInt()
            result += Box(text(offset + 4, 4), offset + 8, next)
            offset = next
        }
        return result
    }

    private fun ByteArray.uint32(offset: Int): Long = ByteBuffer.wrap(this, offset, 4).int.toLong() and 0xffff_ffffL
    private fun ByteArray.text(offset: Int, size: Int): String = copyOfRange(offset, offset + size).toString(Charsets.US_ASCII)
}
