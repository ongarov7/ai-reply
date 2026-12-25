import AVFoundation
import Foundation

struct VoiceAudioChunk: Sendable {
    let pcm: Data
    let level: Double
}

/// Bounded PCM16/24 kHz capture, shared by streaming and the WAV fallback.
/// No audio is persisted and no playback is used to keep the process alive.
@MainActor
final class VoiceAudioCapture {
    enum Failure: Error { case unavailable, overrun }
    private var engine: AVAudioEngine?
    private var installedTap = false
    private let session = DictationAudioSession()
    private let conversionQueue = DispatchQueue(label: "kz.aireply.voice.convert", qos: .userInitiated)
    private var continuation: AsyncThrowingStream<VoiceAudioChunk, Error>.Continuation?

    var isRunning: Bool { engine?.isRunning == true }

    // The tap owns this copy until it queues it. From then on the serial
    // conversion queue is its only reader and nobody mutates the samples.
    private struct CopiedInput: @unchecked Sendable {
        let buffer: AVAudioPCMBuffer
    }

    func start(mixingWithOtherAudio: Bool) throws -> AsyncThrowingStream<VoiceAudioChunk, Error> {
        stop()
        try session.begin(mixingWithOtherAudio: mixingWithOtherAudio)
        let engine = AVAudioEngine()
        self.engine = engine
        let input = engine.inputNode
        let hardware = input.inputFormat(forBus: 0)
        let format = input.outputFormat(forBus: 0)
        guard hardware.sampleRate.isFinite, hardware.sampleRate > 0, hardware.channelCount > 0,
              format.sampleRate.isFinite, format.sampleRate > 0, format.channelCount > 0,
              format.commonFormat != .otherFormat, format.streamDescription.pointee.mBytesPerFrame > 0,
              let output = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 24_000,
                                         channels: 1, interleaved: true),
              let converter = AVAudioConverter(from: format, to: output) else {
            stop()
            throw Failure.unavailable
        }
        let pair = AsyncThrowingStream<VoiceAudioChunk, Error>.makeStream(bufferingPolicy: .bufferingOldest(64))
        continuation = pair.continuation
        let tap = Self.makeTap(converter: converter, queue: conversionQueue, sink: pair.continuation)
        var tapError: NSError?
        let didInstall = ARVoiceInstallTap(engine, format, 4096, tap, &tapError)
        guard didInstall else { stop(); throw tapError ?? Failure.unavailable as NSError }
        installedTap = true
        var startError: NSError?
        guard ARVoiceStartEngine(engine, &startError) else { stop(); throw startError ?? Failure.unavailable as NSError }
        return pair.stream
    }

    nonisolated static func outputCapacity(frames: AVAudioFrameCount, sampleRate: Double) -> AVAudioFrameCount? {
        guard frames > 0, sampleRate.isFinite, sampleRate > 0 else { return nil }
        let scaled = ceil(Double(frames) * 24_000 / sampleRate)
        // No single buffer can exceed the entire recording window. Check the
        // result before converting to UInt32 or adding converter headroom.
        guard scaled > 0, scaled <= VoiceAssistantRecordingPolicy.maximumDuration * 24_000,
              let count = AVAudioFrameCount(exactly: scaled), count <= .max - 64 else { return nil }
        return count + 64
    }

    // AVAudioEngine invokes this block on its own audio thread.
    nonisolated static func makeTap(converter: AVAudioConverter, queue: DispatchQueue,
                                    sink: AsyncThrowingStream<VoiceAudioChunk, Error>.Continuation) -> AVAudioNodeTapBlock {
        let format = converter.inputFormat
        let output = converter.outputFormat
        return { buffer, _ in
            // A route transition can deliver an empty callback or a buffer
            // that no longer matches this session's converter.
            let frames = buffer.frameLength
            guard frames > 0 else { return }
            guard frames <= buffer.frameCapacity, buffer.format == format,
                  let capacity = outputCapacity(frames: frames, sampleRate: format.sampleRate),
                  let copy = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames) else {
                sink.finish(throwing: Failure.unavailable)
                return
            }
            // The engine reuses its memory when the tap returns.
            copy.frameLength = frames
            let source = UnsafeMutableAudioBufferListPointer(buffer.mutableAudioBufferList)
            let target = UnsafeMutableAudioBufferListPointer(copy.mutableAudioBufferList)
            guard source.count == target.count, !source.isEmpty else {
                sink.finish(throwing: Failure.unavailable)
                return
            }
            for (from, to) in zip(source, target) {
                guard from.mNumberChannels == to.mNumberChannels,
                      to.mDataByteSize > 0, from.mDataByteSize >= to.mDataByteSize,
                      let src = from.mData, let dst = to.mData else {
                    sink.finish(throwing: Failure.unavailable)
                    return
                }
                memcpy(dst, src, Int(to.mDataByteSize))
            }
            let input = CopiedInput(buffer: copy)
            queue.async {
                guard let converted = AVAudioPCMBuffer(pcmFormat: output, frameCapacity: capacity) else {
                    sink.finish(throwing: Failure.unavailable)
                    return
                }
                var supplied = false
                var error: NSError?
                let status = converter.convert(to: converted, error: &error) { _, inputStatus in
                    if supplied { inputStatus.pointee = .noDataNow; return nil }
                    supplied = true
                    inputStatus.pointee = .haveData
                    return input.buffer
                }
                guard status != .error, error == nil, converted.frameLength <= converted.frameCapacity,
                      let samples = converted.int16ChannelData?[0] else {
                    sink.finish(throwing: Failure.unavailable)
                    return
                }
                let count = Int(converted.frameLength)
                guard count > 0 else { return }
                var energy = 0.0
                for index in 0..<count { let value = Double(samples[index]) / 32768; energy += value * value }
                let rms = sqrt(energy / Double(count))
                let chunk = VoiceAudioChunk(pcm: Data(bytes: samples, count: count * 2), level: min(1, rms * 12))
                if case .dropped = sink.yield(chunk) { sink.finish(throwing: Failure.overrun) }
            }
        }
    }

    func stop() {
        if let engine {
            var stopError: NSError?
            _ = ARVoiceStopEngine(engine, installedTap, &stopError)
        }
        installedTap = false
        engine = nil
        conversionQueue.sync {}
        continuation?.finish()
        continuation = nil
        try? session.end()
    }

    nonisolated static func wav(pcm: Data) -> Data {
        var result = Data()
        func ascii(_ text: String) { result.append(contentsOf: text.utf8) }
        func integer<T: FixedWidthInteger>(_ value: T) {
            var little = value.littleEndian
            withUnsafeBytes(of: &little) { result.append(contentsOf: $0) }
        }
        ascii("RIFF"); integer(UInt32(36 + pcm.count)); ascii("WAVEfmt ")
        integer(UInt32(16)); integer(UInt16(1)); integer(UInt16(1))
        integer(UInt32(24_000)); integer(UInt32(48_000)); integer(UInt16(2)); integer(UInt16(16))
        ascii("data"); integer(UInt32(pcm.count)); result.append(pcm)
        return result
    }
}
