# Local object detectors

Watchtower streams and records without a detector. Object detection is optional and off on a new station. The macOS Vision adapter offers an OS-provided person and animal detector plus an offline path for compatible Core ML models. Other platforms retain camera capture and motion processing. [Apple Vision object recognition](https://developer.apple.com/documentation/vision/recognizing-objects-in-live-capture)

## Discover and select

Run `scripts/build-native` and `scripts/build-vision` on macOS. Start the station, then use **Storage & diagnostics** or `./watchtower detectors` to see available models, source versions, declared labels, host architecture and inference counters. The API exposes the same information at administrator-only `GET /v1/detectors`. Set a model, enable object detection, and adjust the inference interval and confidence floor in Command or through `POST /v1/storage`:

```json
{"object_enabled":1,"object_model":"apple-vision","object_interval_ms":8000,"object_confidence_percent":30}
```

The interval accepts 4,000–12,000 ms per camera. The global floor accepts 30–99 percent. Each zone's confidence setting and class filter also apply. Changing the policy clears pending object presence and reactive recording state. Object observations identify a class and box, without face recognition, demographics or persistent identity tracking.

With native LAN frame workers enabled, the gateway can warm the built-in Vision detector before serving camera requests. A compatible adapter analyzes a generated blank image once at startup. The capability check and warmup share a 2.5-second deadline. The gateway starts if the adapter is unavailable or warming fails.

## Install an imported detector

Use a model from an approved source with documented weights, labels and redistribution terms. The compatible input is a Core ML detector with an image input and `confidence` and `coordinates` multi-array outputs that Vision exposes as recognized objects. The import probe rejects incompatible or nonfunctional models. Apple lists YOLOv3 variants for categories such as vehicles and bicycles. Package, forklift and other specialist classes require a compatible model trained to produce those labels. An installation label list grants output admission and does not teach a class. [Apple Core ML model gallery](https://developer.apple.com/machine-learning/models/)

For a standalone `.mlmodel` file, compile locally to a new destination. Existing `.mlmodelc` trees can be installed directly. If your model uses `.mlpackage`, compile it separately with Apple tooling first. [Apple Core ML compilation guidance](https://developer.apple.com/documentation/coreml/analyzing-a-core-ml-model-s-performance-in-xcode)

```sh
./watchtower model-compile /absolute/Approved.mlmodel /absolute/Approved.mlmodelc
./watchtower model-digest /absolute/Approved.mlmodelc
./watchtower model-install /absolute/Approved.mlmodelc EXPECTED_SHA256 v1 LICENSE_ID person,car,bicycle
```

Run installation with the station stopped. The digest covers ordered relative file names, file lengths and individual SHA-256 hashes. If you compile locally, verify the source file against a trusted publisher receipt before compilation and record the resulting tree digest. An untrusted digest supplied with a file provides no independent provenance. Installation copies at most 96 MiB and 256 entries into private storage, rejects links, runs a local synthetic image probe and pins the installed copy. The station holds up to four imported models. Remove one offline with `./watchtower model-remove SHA256 --confirm`. Model installation and the station perform no downloads. On restart, the catalog lists the installed versions. Select an imported detector with its tree SHA-256 as `object_model`.

Imported inference uses CPU only, has an 800 ms integrity check and a 2,500 ms inference deadline, receives at most a 1 MiB privacy-filtered JPEG, and returns at most 24 detections. An altered model blocks inference while recording continues. Performance diagnostics report station elapsed time for inference attempts, including input preparation and integrity verification. Presence events still require the successful observations described in [Perimeter](perimeter.md).

The stock Vision detector is supplied by the operating system. Watchtower redistributes no Apple runtime or external weights. Record the model publisher’s license at installation and consult it before redistributing any weights or compiled artifacts. Station backups retain settings and diagnostics. Keep approved model artifacts and digest receipts separately, then reinstall the same pinned tree after restoration or choose another detector.

A local Intel macOS check compiled and installed Apple’s YOLOv3TinyInt8LUT and recorded bicycle and dog observations from the public Darknet example image. One sampled upload reported 1,789 ms of station inference time. The sample checks compatibility and event wiring. It is not a field accuracy benchmark. [Apple model catalog](https://developer.apple.com/machine-learning/models/) · [Darknet example](https://pjreddie.com/darknet/yolo/)
