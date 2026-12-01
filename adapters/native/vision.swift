import CoreML
import Foundation
import Vision

struct Detection: Encodable {
    var label: String
    var confidence: Float
    var rect: [Int]
}

struct Inference: Encodable {
    var model: String
    var detections: [Detection]
}

enum DetectorError: Error {
    case invalidArguments, invalidImage, incompatibleModel
}

func detection(_ label: String, _ confidence: Float, _ bounds: CGRect) -> Detection? {
    guard confidence.isFinite, (0...1).contains(confidence),
          [bounds.minX, bounds.minY, bounds.maxX, bounds.maxY].allSatisfy({ $0.isFinite }) else { return nil }
    func coordinate(_ point: CGFloat) -> Int {
        Int((1000 * max(0, min(1, point))).rounded())
    }
    return Detection(label: label, confidence: confidence, rect: [
        coordinate(bounds.minX), coordinate(1 - bounds.maxY),
        coordinate(bounds.maxX), coordinate(1 - bounds.minY),
    ])
}

func imageData() throws -> Data {
    let input = FileHandle.standardInput
    var data = Data()
    while let chunk = try input.read(upToCount: 65536), !chunk.isEmpty {
        data.append(chunk)
        guard data.count <= 1_048_576 else { throw DetectorError.invalidImage }
    }
    guard !data.isEmpty else { throw DetectorError.invalidImage }
    return data
}

func coreMLRequest(_ path: String) throws -> VNCoreMLRequest {
    let configuration = MLModelConfiguration()
    configuration.computeUnits = .cpuOnly
    let model = try MLModel(contentsOf: URL(fileURLWithPath: path, isDirectory: true), configuration: configuration)
    let inputs = model.modelDescription.inputDescriptionsByName.values
    let outputs = model.modelDescription.outputDescriptionsByName
    guard inputs.contains(where: { $0.type == .image }),
          outputs["confidence"]?.type == .multiArray,
          outputs["coordinates"]?.type == .multiArray else { throw DetectorError.incompatibleModel }
    let request = VNCoreMLRequest(model: try VNCoreMLModel(for: model))
    request.imageCropAndScaleOption = .scaleFill
    return request
}

func objectResults(_ request: VNCoreMLRequest) throws -> [Detection] {
    guard let results = request.results as? [VNRecognizedObjectObservation] else {
        throw DetectorError.incompatibleModel
    }
    return results.prefix(24).compactMap { result in
        guard let label = result.labels.first else { return nil }
        return detection(label.identifier.lowercased(), label.confidence, result.boundingBox)
    }
}

func capabilities() -> [String: Any] {
    [
        "architecture": machineArchitecture(),
        "logical_cpus": ProcessInfo.processInfo.activeProcessorCount,
        "memory_bytes": ProcessInfo.processInfo.physicalMemory,
        "os_version": ProcessInfo.processInfo.operatingSystemVersionString,
        "builtin": ["person", "animal"],
        "builtin_warmup": true,
        "imported_compute": "cpu-only",
    ]
}

func machineArchitecture() -> String {
#if arch(arm64)
    return "arm64"
#elseif arch(x86_64)
    return "x86_64"
#else
    return "unknown"
#endif
}

func write(_ inference: Inference) throws {
    FileHandle.standardOutput.write(try JSONEncoder().encode(inference))
}

func blankImage(width: Int, height: Int) throws -> CGImage {
    guard let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else {
        throw DetectorError.invalidImage
    }
    context.setFillColor(CGColor(gray: 0, alpha: 1))
    context.fill(CGRect(x: 0, y: 0, width: width, height: height))
    guard let image = context.makeImage() else { throw DetectorError.invalidImage }
    return image
}

func builtin(_ analyzer: VNImageRequestHandler) throws -> Inference {
    let human = VNDetectHumanRectanglesRequest()
    human.upperBodyOnly = false
    let animal = VNRecognizeAnimalsRequest()
    try analyzer.perform([human, animal])
    var detections = (human.results ?? []).compactMap { detection("person", $0.confidence, $0.boundingBox) }
    for object in animal.results ?? [] {
        guard let match = object.labels.first,
              let found = detection("animal", match.confidence, object.boundingBox) else { continue }
        detections.append(found)
    }
    let os = ProcessInfo.processInfo.operatingSystemVersion
    let runtime = "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)"
    let model = "apple-vision/\(runtime)/person-\(human.revision)/animal-\(animal.revision)"
    return Inference(model: model, detections: Array(detections.prefix(24)))
}

do {
    let args = Array(CommandLine.arguments.dropFirst())
    switch args.first {
    case "--capabilities" where args.count == 1:
        FileHandle.standardOutput.write(try JSONSerialization.data(withJSONObject: capabilities(), options: [.sortedKeys]))
    case "--warm" where args.count == 1:
        let image = try blankImage(width: 320, height: 240)
        _ = try builtin(VNImageRequestHandler(cgImage: image, orientation: .up))
    case "--compile" where args.count == 3:
        let source = URL(fileURLWithPath: args[1])
        let destination = URL(fileURLWithPath: args[2], isDirectory: true)
        let info = try source.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard args[1].hasPrefix("/"), args[2].hasPrefix("/"), source.pathExtension == "mlmodel",
              destination.pathExtension == "mlmodelc", info.isRegularFile == true, info.isSymbolicLink != true,
              let size = info.fileSize, (1...100_663_296).contains(size) else { throw DetectorError.invalidArguments }
        let compiled = try MLModel.compileModel(at: source)
        defer { try? FileManager.default.removeItem(at: compiled) }
        try FileManager.default.moveItem(at: compiled, to: destination)
    case "--check" where args.count == 2:
        let request = try coreMLRequest(args[1])
        let image = try blankImage(width: 64, height: 64)
        try VNImageRequestHandler(cgImage: image, orientation: .up).perform([request])
        _ = try objectResults(request)
    case "--model" where args.count == 2:
        let request = try coreMLRequest(args[1])
        try VNImageRequestHandler(data: imageData(), orientation: .up).perform([request])
        try write(Inference(model: "coreml", detections: try objectResults(request)))
    case nil:
        let analyzer = try VNImageRequestHandler(data: imageData(), orientation: .up)
        try write(builtin(analyzer))
    default:
        throw DetectorError.invalidArguments
    }
} catch {
    FileHandle.standardError.write(Data("Vision could not validate or analyze the input\n".utf8))
    exit(1)
}
