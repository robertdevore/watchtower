# Contributing

Keep product policy in Kujo and isolate host-specific work in adapters. Use synthetic or authorized nonsensitive media for regression tests. Record platform and device evidence when adding compatibility claims.

Build with `scripts/build-native`. Run the Kujo evaluators and `python3 tests/integration.py` from the repository root. Use `scripts/build-android` when changing Android capture or the device protocol. Keep test artifacts and private configuration outside source control.
