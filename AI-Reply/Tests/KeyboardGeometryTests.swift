import UIKit
import XCTest
@testable import AIReply

/// Key geometry across phone and tablet widths: no dead zones, no height jumps,
/// no key too small to hit.
final class KeyboardGeometryTests: XCTestCase {

    /// iPhone SE (1st), SE / mini, 12-16, 16 Pro, Pro Max, and a landscape.
    private let portraitWidths: [CGFloat] = [320, 375, 390, 393, 402, 414, 428, 430, 440]
    private let duoAndPadSizes = [
        CGSize(width: 466, height: 678), CGSize(width: 951, height: 669),
        CGSize(width: 1024, height: 768), CGSize(width: 1366, height: 1024), CGSize(width: 834, height: 1194)
    ]

    private func sizings() -> [KeyboardSizing] {
        portraitWidths.map { KeyboardSizing(width: $0, isLandscape: false) }
            + [KeyboardSizing(width: 844, isLandscape: true)]
    }

    private func allPages(_ options: KeyboardPageOptions = KeyboardPageOptions()) -> [KeyboardPageSpec] {
        KeyboardLanguage.allCases.flatMap { language in
            [KeyboardPlane.letters, .numbers, .symbols].map {
                KeyboardLayout.page(language: language, plane: $0, options: options)
            }
        }
    }

    private func overlaps(_ a: CGRect, _ b: CGRect) -> Bool {
        let intersection = a.intersection(b)
        return !intersection.isNull && intersection.width > 0 && intersection.height > 0
    }

    func testWideScreensKeepFullHeightKeysUnlessVerticalSpaceIsCompact() {
        let phone = KeyboardSizing(width: 844, screenHeight: 390)
        XCTAssertEqual(phone.natural(rows: 5).key, 30)

        let page = KeyboardLayout.page(language: .kazakh, plane: .letters, options: KeyboardPageOptions())
        for size in duoAndPadSizes {
            let sizing = KeyboardSizing(width: size.width, screenHeight: size.height, scale: 2)
            let area = sizing.keyAreaHeight(maximumRows: 5)
            let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
            for key in layout.keys {
                XCTAssertGreaterThanOrEqual(key.frame.height, 44, "\(size) \(key.action)")
                XCTAssertLessThanOrEqual(key.frame.maxX, size.width)
                XCTAssertLessThanOrEqual(key.frame.maxY, area)
            }
        }
    }

    /// Exact boundary coordinates matter on 3x displays: decimal thirds
    /// must remain half-open after CGRect reconstructs origin + width.
    func testHitPartitionsShareExactEdgesAtEveryDisplayScale() {
        for scale: CGFloat in [2, 3] {
            for width: CGFloat in [320, 375, 390, 430] {
                let sizing = KeyboardSizing(width: width, isLandscape: false, scale: scale)
                let options = KeyboardPageOptions(showsNextKeyboardKey: true, showsLanguageKey: true, field: .email)
                for page in allPages(options) {
                    let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: sizing.keyAreaHeight(maximumRows: 5))
                    var previousRowBottom: CGFloat = 0
                    for rowIndex in page.rows.indices {
                        let row = layout.keys.filter { $0.row == rowIndex }
                        XCTAssertEqual(row.first!.hitFrame.minY, previousRowBottom)
                        previousRowBottom = row.first!.hitFrame.maxY
                        for (left, right) in zip(row, row.dropFirst()) {
                            XCTAssertEqual(left.hitFrame.maxX, right.hitFrame.minX)
                            let boundary = CGPoint(x: right.hitFrame.minX, y: right.hitFrame.midY)
                            XCTAssertEqual(layout.keys.filter { $0.hitFrame.contains(boundary) }.count, 1)
                            XCTAssertEqual(layout.key(at: boundary)?.action, right.action)
                            let before = CGPoint(x: boundary.x.nextDown, y: boundary.y)
                            XCTAssertEqual(layout.key(at: before)?.action, left.action)
                        }
                    }
                    XCTAssertEqual(previousRowBottom, layout.size.height)
                }
            }
        }
    }

    func testBottomRowRemainsExclusiveInEveryFieldAndControlCombination() {
        for sizing in sizings() {
            for field: KeyboardFieldKind in [.text, .email, .url, .social] {
                for globe in [false, true] {
                    for languageKey in [false, true] {
                        var options = KeyboardPageOptions(showsNextKeyboardKey: globe, showsLanguageKey: languageKey, field: field)
                        options.showsEmojiKey = KeyboardGeometry.fitsEmojiKey(options: options, sizing: sizing)
                        for page in allPages(options) {
                            let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: sizing.keyAreaHeight(maximumRows: 5))
                            let row = layout.keys.filter { $0.row == page.rows.count - 1 }
                            for key in row {
                                XCTAssertGreaterThan(key.frame.width, 0)
                                XCTAssertGreaterThanOrEqual(key.frame.minX, 0)
                                XCTAssertLessThanOrEqual(key.frame.maxX, sizing.width)
                                for other in row where other.action != key.action {
                                    XCTAssertFalse(overlaps(key.hitFrame, other.hitFrame), "\(field) \(key.action) \(other.action)")
                                }
                            }
                            let space = row.first { $0.action == .space }!
                            for x in stride(from: space.frame.minX + 0.25, to: space.frame.maxX, by: 1) {
                                XCTAssertEqual(layout.key(at: CGPoint(x: x, y: space.frame.midY))?.action, .space)
                            }
                            if globe { XCTAssertTrue(row.contains { $0.action == .nextKeyboard }) }
                            if languageKey { XCTAssertTrue(row.contains { $0.action == .nextLanguage }) }
                        }
                    }
                }
            }
        }
    }

    func testSpaceGainsWidthWithoutBorrowingItsNeighboursHitAreas() {
        for width: CGFloat in [375, 390, 393, 430, 440] {
            let sizing = KeyboardSizing(width: width, isLandscape: false)
            let options = KeyboardPageOptions(showsEmojiKey: true)
            let page = KeyboardLayout.page(language: .russian, plane: .letters, options: options)
            var legacyRows = page.rows
            legacyRows[legacyRows.count - 1].slots = legacyRows.last!.slots.map { slot in
                switch slot.action {
                case .some(.plane(_)), .some(.nextLanguage), .some(.nextKeyboard):
                    return .key(slot.action!, .units(KeyboardLayout.latinModifierWidth))
                case .returnKey?: return .key(.returnKey, .units(2.75))
                default: return slot
                }
            }
            let legacy = KeyboardPageSpec(language: page.language, plane: page.plane, columns: page.columns, rows: legacyRows)
            let area = sizing.keyAreaHeight(maximumRows: 5)
            let currentLayout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
            let oldLayout = KeyboardGeometry.layout(page: legacy, sizing: sizing, areaHeight: area)
            let currentSpace = currentLayout.keys.first { $0.action == .space }!
            let oldSpace = oldLayout.keys.first { $0.action == .space }!
            XCTAssertGreaterThanOrEqual(currentSpace.frame.width / oldSpace.frame.width, width >= 430 ? 1.25 : 1.15)
            for key in currentLayout.keys where key.row == page.rows.count - 1 && key.action != .space {
                XCTAssertFalse(overlaps(currentSpace.hitFrame, key.hitFrame))
            }
        }
    }

    func testResultActionsFitAllWidthsLanguagesAndLargerTextWithoutOverlap() {
        for width in portraitWidths + [568, 844] + duoAndPadSizes.map(\.width) {
            for language in AppLanguage.allCases {
                for fontSize: CGFloat in [14, 20] {
                    let strings = AIReplyStrings.forLanguage(language)
                    let font = UIFont.systemFont(ofSize: fontSize, weight: .medium)
                    let measured = ceil((strings.regenerate as NSString).size(withAttributes: [.font: font]).width) + 44
                    let layout = ReplyResultActionsLayout(width: width - 26, regenerateWidth: measured, insertWidth: 108)
                    let frames = [layout.back, layout.regenerate, layout.edit, layout.previous, layout.version, layout.next, layout.insert]
                    for (index, frame) in frames.enumerated() {
                        XCTAssertGreaterThanOrEqual(frame.minX, 0)
                        XCTAssertLessThanOrEqual(frame.maxX, width - 26)
                        XCTAssertLessThanOrEqual(frame.maxY, layout.height)
                        XCTAssertGreaterThanOrEqual(frame.height, 44)
                        if index != 4 { XCTAssertGreaterThanOrEqual(frame.width, 44) }
                        for other in frames.dropFirst(index + 1) { XCTAssertFalse(overlaps(frame, other)) }
                    }
                    XCTAssertEqual(layout.regenerate.minY, layout.back.minY)
                    XCTAssertGreaterThan(layout.regenerate.width, layout.back.width * 2)
                }
            }
        }
    }

    func testResultControlsUseASecondRowOnlyWhenNeeded() {
        let compact = ReplyResultActionsLayout(width: 294, regenerateWidth: 150, insertWidth: 108)
        let landscape = ReplyResultActionsLayout(width: 818, regenerateWidth: 150, insertWidth: 108)
        XCTAssertEqual(compact.height, 94)
        XCTAssertEqual(compact.insert.minY, 50)
        XCTAssertEqual(landscape.height, 44)
        XCTAssertEqual(landscape.insert.minY, 0)
    }

    /// Every point of the key area belongs to exactly one key. This is the
    /// test that fails if a gap, a margin or a spacer swallows a touch.
    func testHitFramesTileTheWholeKeyArea() {
        let options = KeyboardPageOptions(showsNextKeyboardKey: true, showsLanguageKey: true)
        for sizing in sizings() {
            let area = sizing.keyAreaHeight(maximumRows: 5)
            for page in allPages(options) {
                let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
                var y: CGFloat = 0.5
                while y < area {
                    var x: CGFloat = 0.5
                    while x < sizing.width {
                        let point = CGPoint(x: x, y: y)
                        let owners = layout.keys.filter { $0.hitFrame.contains(point) }.count
                        XCTAssertEqual(owners, 1, "\(page.language) \(page.plane) w=\(sizing.width) at \(point)")
                        if owners != 1 { return }
                        x += 3
                    }
                    y += 3
                }
            }
        }
    }

    /// Letters, numbers and symbols of every enabled layout share one height,
    /// so the keyboard never jumps under the conversation.
    func testEveryPageFitsTheSameHeight() {
        for sizing in sizings() {
            let area = sizing.keyAreaHeight(maximumRows: KeyboardLayout.maximumRowCount(languages: KeyboardLanguage.cycleOrder))
            for page in allPages() {
                let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
                XCTAssertEqual(layout.size.height, area)
                let bottom = layout.keys.map(\.frame.maxY).max() ?? 0
                XCTAssertLessThanOrEqual(bottom, area - sizing.bottomInset + 0.5, "\(page.language) \(page.plane)")
                XCTAssertGreaterThanOrEqual(bottom, area - sizing.bottomInset - 1.5, "\(page.language) \(page.plane) leaves a gap")
            }
        }
    }

    /// The five-row Kazakh page must not buy its extra row with tiny keys.
    func testKeysStayComfortable() {
        for width in portraitWidths where width >= 375 {
            let sizing = KeyboardSizing(width: width, isLandscape: false)
            let area = sizing.keyAreaHeight(maximumRows: 5)
            for page in allPages() {
                let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
                for key in layout.keys {
                    XCTAssertGreaterThanOrEqual(key.frame.height, 40, "\(page.language) \(page.plane) w=\(width)")
                    XCTAssertGreaterThanOrEqual(key.frame.width, 27, "\(key.action) w=\(width)")
                }
            }
        }
    }

    /// The Kazakh row is centred, and its keys are the size of the keys below.
    func testKazakhTopRowIsCentredWithFullSizeKeys() {
        let sizing = KeyboardSizing(width: 390, isLandscape: false)
        let page = KeyboardLayout.page(language: .kazakh, plane: .letters, options: KeyboardPageOptions())
        let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: sizing.keyAreaHeight(maximumRows: 5))
        let top = layout.keys.filter { $0.row == 0 }
        let second = layout.keys.filter { $0.row == 1 }
        XCTAssertEqual(top.count, 9)
        XCTAssertEqual(second.count, 11)
        XCTAssertEqual(top[0].frame.width, second[0].frame.width, accuracy: 0.5)
        let leftMargin = top.first!.frame.minX
        let rightMargin = sizing.width - top.last!.frame.maxX
        XCTAssertEqual(leftMargin, rightMargin, accuracy: 1)
        XCTAssertGreaterThan(leftMargin, second[0].frame.minX + second[0].frame.width * 0.9)
        // ...and the margin still belongs to the edge keys.
        XCTAssertEqual(layout.key(at: CGPoint(x: 2, y: top[0].frame.midY))?.action, .character("ә"))
        XCTAssertEqual(layout.key(at: CGPoint(x: 388, y: top[0].frame.midY))?.action, .character("һ"))
    }

    /// 123, the layout key and return are the same size on every layout, so
    /// switching language does not move them under the thumb.
    func testBottomRowIsIdenticalAcrossLayouts() {
        let sizing = KeyboardSizing(width: 393, isLandscape: false)
        let area = sizing.keyAreaHeight(maximumRows: 5)
        let frames = KeyboardLanguage.allCases.map { language -> [CGRect] in
            let page = KeyboardLayout.page(language: language, plane: .letters, options: KeyboardPageOptions())
            let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: area)
            let lastRow = layout.keys.map(\.row).max()!
            return layout.keys.filter { $0.row == lastRow }.map(\.frame)
        }
        for other in frames.dropFirst() {
            XCTAssertEqual(other.count, frames[0].count)
            for (a, b) in zip(frames[0], other) {
                XCTAssertEqual(a.minX, b.minX, accuracy: 0.5)
                XCTAssertEqual(a.width, b.width, accuracy: 0.5)
            }
        }
    }

    func testTouchesOffThePageResolveToTheNearestKey() {
        let sizing = KeyboardSizing(width: 390, isLandscape: false)
        let page = KeyboardLayout.page(language: .english, plane: .letters, options: KeyboardPageOptions())
        let layout = KeyboardGeometry.layout(page: page, sizing: sizing, areaHeight: sizing.keyAreaHeight(maximumRows: 4))
        XCTAssertEqual(layout.key(at: CGPoint(x: -10, y: -10))?.action, .character("q"))
        XCTAssertEqual(layout.key(at: CGPoint(x: 500, y: -10))?.action, .character("p"))
    }

    // MARK: Persona row

    /// Roughly "Друг", "Клиент", "Коллега", "Партнёр" at the row's 14pt font.
    private let fourPersonas: [CGFloat] = [33, 47, 56, 58]
    /// Roughly their icons at 12pt, each with the 4pt gap before the name.
    private let fourIcons: [CGFloat] = [20, 14, 17, 25]

    func testVoiceCaptionReclaimsCreateButtonSpaceDuringRecording() {
        for width in portraitWidths {
            let mic = PersonaRowLayout.watchActionWidth
            let ordinary = PersonaRowLayout(width: width, textWidths: fourPersonas, trailingActionWidth: mic)
            let dictation = PersonaRowLayout(width: width, textWidths: fourPersonas, trailingActionWidth: mic,
                                             showsCreateAction: false)

            XCTAssertTrue(dictation.createFrame.isEmpty)
            XCTAssertEqual(dictation.personasFrame.minX, PersonaRowLayout.edgeInset)
            XCTAssertGreaterThanOrEqual(dictation.personasFrame.width - ordinary.personasFrame.width,
                                        PersonaRowLayout.actionWidth)
            XCTAssertEqual(dictation.trailingFrame, ordinary.trailingFrame)
        }
    }

    /// ✨ comes first, at the leading edge; the personas follow it, in order,
    /// and fill the rest of the row. There is no other action on the row.
    /// (Below 375pt four Russian names scroll; see the crowded-row test.)
    func testPersonaRowStartsWithCreateAndPersonasFollowIt() {
        for width in portraitWidths + [844] + duoAndPadSizes.map(\.width) where width >= 375 {
            let row = PersonaRowLayout(width: width, textWidths: fourPersonas)
            let create = row.createFrame
            XCTAssertEqual(create, CGRect(x: 8, y: 0, width: 64, height: 44), "w=\(width)")

            XCTAssertEqual(row.pillFrames.count, 4)
            let pills = row.pillFrames.map { $0.offsetBy(dx: row.personasFrame.minX, dy: 0) }
            XCTAssertEqual(pills[0].minX - create.maxX, PersonaRowLayout.spacing, accuracy: 0.01, "one gap after ✨")
            for (left, right) in zip(pills, pills.dropFirst()) {
                XCTAssertEqual(right.minX - left.maxX, PersonaRowLayout.spacing, accuracy: 0.01)
            }
            for pill in pills {
                XCTAssertEqual(pill.minY, create.minY)
                XCTAssertEqual(pill.height, create.height)
                // Nothing past the trailing inset: no slot is left for a "+".
                XCTAssertLessThanOrEqual(pill.maxX, width - PersonaRowLayout.edgeInset + 0.01, "w=\(width)")
            }
            XCTAssertFalse(row.scrolls, "four personas fit at w=\(width)")
            // Stretched to the trailing edge, unless each already got the
            // largest stretch allowed.
            let slack = width - PersonaRowLayout.edgeInset - pills[3].maxX
            let stretched = pills[0].width - (fourPersonas[0] + PersonaRowLayout.paddings[0] * 2)
            if stretched < PersonaRowLayout.maximumStretch {
                XCTAssertLessThan(slack, CGFloat(pills.count), "w=\(width)")
            }
        }
    }

    /// The suggestion strip covers exactly the personas' viewport: everything
    /// right of ✨ and nothing of ✨ itself, so ✨ stays visible and tappable
    /// while a word is typed.
    func testSuggestionAreaIsTheRowRightOfCreate() {
        for width in portraitWidths {
            let row = PersonaRowLayout(width: width, textWidths: fourPersonas)
            XCTAssertFalse(row.personasFrame.intersects(row.createFrame), "w=\(width)")
            XCTAssertEqual(row.personasFrame.minX, row.createFrame.maxX + PersonaRowLayout.spacing / 2)
            XCTAssertEqual(row.personasFrame.maxX, width)
            XCTAssertEqual(row.personasFrame.minY, 0)
            XCTAssertEqual(row.personasFrame.height, PersonaRowLayout.height)
        }
    }

    /// Neither ✨ nor the strip's area depends on the personas, so a new
    /// template, a rename or a language switch never moves them.
    func testCreateAndSuggestionAreaNeverMove() {
        let reference = PersonaRowLayout(width: 393, textWidths: fourPersonas)
        for texts in [[], [40], fourPersonas, Array(repeating: CGFloat(90), count: 8)] {
            let row = PersonaRowLayout(width: 393, textWidths: texts)
            XCTAssertEqual(row.createFrame, reference.createFrame)
            XCTAssertEqual(row.personasFrame, reference.personasFrame)
        }
    }

    /// Too many personas for the width: they keep the tightest padding and
    /// scroll, never cut a name, and never slide under ✨.
    func testCrowdedPersonaRowScrollsRightOfCreate() {
        let texts = Array(repeating: CGFloat(80), count: 7)
        let row = PersonaRowLayout(width: 375, textWidths: texts)
        XCTAssertTrue(row.scrolls)
        let tightest = PersonaRowLayout.paddings.last!
        for pill in row.pillFrames {
            XCTAssertEqual(pill.width, 80 + tightest * 2)
            XCTAssertGreaterThanOrEqual(pill.minX, 0, "content starts inside the viewport, after ✨")
        }
        XCTAssertEqual(row.contentWidth, row.pillFrames.last!.maxX + PersonaRowLayout.edgeInset)
    }

    func testEmptyPersonaRowStillOffersCreate() {
        let row = PersonaRowLayout(width: 390, textWidths: [])
        XCTAssertTrue(row.pillFrames.isEmpty)
        XCTAssertFalse(row.scrolls)
        XCTAssertFalse(row.showsIcons)
        XCTAssertEqual(row.createFrame.minX, PersonaRowLayout.edgeInset)
    }

    // MARK: Persona icons

    /// Icons first, then every padding without them, then scrolling: on a Max
    /// row the four fit with icons; on the 393 and 375 phones they keep
    /// their names and lose the icons; at 320 they scroll, without icons.
    func testIconsAreTheFirstThingTheRowGivesUp() {
        let wide = PersonaRowLayout(width: 500, textWidths: fourPersonas, iconWidths: fourIcons)
        XCTAssertTrue(wide.showsIcons)
        XCTAssertFalse(wide.scrolls)
        XCTAssertEqual(wide.pillFrames[0].width, fourPersonas[0] + fourIcons[0] + 14 * 2 + stretch(of: wide, padding: 14, icons: true), accuracy: 0.01)

        let regular = PersonaRowLayout(width: 393, textWidths: fourPersonas, iconWidths: fourIcons)
        XCTAssertFalse(regular.showsIcons, "no padding has room for the icons at 393")
        XCTAssertFalse(regular.scrolls)
        XCTAssertEqual(regular.pillFrames[0].width, fourPersonas[0] + 11 * 2 + stretch(of: regular, padding: 11, icons: false), accuracy: 0.01)

        let compact = PersonaRowLayout(width: 375, textWidths: fourPersonas, iconWidths: fourIcons)
        XCTAssertFalse(compact.showsIcons)
        XCTAssertFalse(compact.scrolls)
        XCTAssertEqual(compact.pillFrames[0].width, fourPersonas[0] + 8 * 2 + stretch(of: compact, padding: 8, icons: false), accuracy: 0.01)

        let narrow = PersonaRowLayout(width: 320, textWidths: fourPersonas, iconWidths: fourIcons)
        XCTAssertFalse(narrow.showsIcons, "a row that scrolls never shows icons")
        XCTAssertTrue(narrow.scrolls)
        XCTAssertEqual(narrow.pillFrames.map(\.width), fourPersonas.map { $0 + PersonaRowLayout.paddings.last! * 2 })
    }

    /// The extra each pill got from stretching, given the padding the row chose.
    private func stretch(of row: PersonaRowLayout, padding: CGFloat, icons: Bool) -> CGFloat {
        let content = zip(fourPersonas, fourIcons).map { $0 + (icons ? $1 : 0) + padding * 2 }.reduce(0, +)
        let available = row.personasFrame.width - PersonaRowLayout.spacing / 2 - PersonaRowLayout.edgeInset
        let slack = available - content - PersonaRowLayout.spacing * 3
        return min(PersonaRowLayout.maximumStretch, (slack / 4).rounded(.down))
    }

    /// Icons never change a pill's height, the row's height or where ✨ is.
    func testIconsNeverMoveCreateOrChangeHeights() {
        for width in portraitWidths {
            let plain = PersonaRowLayout(width: width, textWidths: fourPersonas)
            let withIcons = PersonaRowLayout(width: width, textWidths: fourPersonas, iconWidths: fourIcons)
            XCTAssertEqual(withIcons.createFrame, plain.createFrame, "w=\(width)")
            XCTAssertEqual(withIcons.personasFrame, plain.personasFrame, "w=\(width)")
            for pill in withIcons.pillFrames {
                XCTAssertEqual(pill.height, PersonaRowLayout.pillHeight)
                XCTAssertEqual(pill.minY, plain.pillFrames[0].minY)
            }
            if !withIcons.showsIcons {
                XCTAssertEqual(withIcons.pillFrames, plain.pillFrames, "no icons means exactly the row without them, w=\(width)")
            }
        }
    }

    /// The real built-in names and icons, measured the way `TemplateBarView`
    /// measures them, in every app language and on the widths that matter:
    /// a row that shows icons never scrolls and never runs past its inset; a
    /// row that scrolls has dropped them.
    func testRealNamesFitOrFallBack() throws {
        let font = UIFont.systemFont(ofSize: 14, weight: .medium)
        let symbols = UIImage.SymbolConfiguration(pointSize: 12, weight: .medium)
        let templates = ReplyConfiguration.initial.visibleTemplates
        let icons = try templates.map { template -> CGFloat in
            let image = try XCTUnwrap(UIImage(systemName: template.relationship.symbolName, withConfiguration: symbols))
            return ceil(image.size.width) + 4
        }
        for language in AppLanguage.allCases {
            let texts = templates.map {
                ceil(($0.displayName(appLanguage: language) as NSString).size(withAttributes: [.font: font]).width)
            }
            for width: CGFloat in [320, 375, 393, 430] {
                let row = PersonaRowLayout(width: width, textWidths: texts, iconWidths: icons)
                let label = "\(language.rawValue) w=\(width)"
                XCTAssertFalse(row.showsIcons && row.scrolls, label)
                for (index, pill) in row.pillFrames.enumerated() {
                    let content = texts[index] + (row.showsIcons ? icons[index] : 0)
                    XCTAssertGreaterThanOrEqual(pill.width, content + PersonaRowLayout.paddings.last! * 2 - 0.01, "\(label): a cut name")
                }
                if !row.scrolls {
                    XCTAssertLessThanOrEqual(row.personasFrame.minX + row.pillFrames.last!.maxX,
                                             width - PersonaRowLayout.edgeInset + 0.01, label)
                }
                let withoutIcons = PersonaRowLayout(width: width, textWidths: texts)
                if row.scrolls { XCTAssertTrue(withoutIcons.scrolls, "\(label): scrolled while names alone fit") }
            }
            // Every language's four fit without scrolling from 375pt up.
            XCTAssertFalse(PersonaRowLayout(width: 375, textWidths: texts, iconWidths: icons).scrolls, language.rawValue)
        }
    }
}
