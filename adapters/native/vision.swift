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

func detection(_ label: String, _ confidence: Float, _ bounds: CGRect) -> Detection {
    func coordinate(_ point: CGFloat) -> Int {
        return Int((1000 * max(0, min(1, point))).rounded())
    }
    return Detection(label: label, confidence: confidence, rect: [
        coordinate(bounds.minX), coordinate(1 - bounds.maxY),
        coordinate(bounds.maxX), coordinate(1 - bounds.minY),
    ])
}

do {
    let handle = FileHandle.standardInput
    let maxBytes = 1_048_576
    var data = Data()
    while let chunk = try handle.read(upToCount: 65536), !chunk.isEmpty {
        data.append(chunk)
        guard data.count <= maxBytes else { exit(2) }
    }
    guard !data.isEmpty else { exit(2) }
    let human = VNDetectHumanRectanglesRequest()
    human.upperBodyOnly = false
    let animal = VNRecognizeAnimalsRequest()
    let analyzer = VNImageRequestHandler(data: data, orientation: .up)
    try analyzer.perform([human, animal])
    var detections = (human.results ?? []).map { detection("person", $0.confidence, $0.boundingBox) }
    for object in animal.results ?? [] {
        guard let match = object.labels.first else { continue }
        detections.append(detection("animal", match.confidence, object.boundingBox))
    }
    let os = ProcessInfo.processInfo.operatingSystemVersion
    let runtime = "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)"
    let model = "apple-vision/\(runtime)/person-\(human.revision)/animal-\(animal.revision)"
    let encoded = try JSONEncoder().encode(Inference(model: model, detections: Array(detections.prefix(24))))
    FileHandle.standardOutput.write(encoded)
} catch {
    FileHandle.standardError.write(Data("Vision could not analyze the frame\n".utf8))
    exit(1)
}
