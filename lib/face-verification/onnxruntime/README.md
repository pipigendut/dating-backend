# Native ONNX Runtime Library Setup

This directory holds the native ONNX Runtime shared library required by `onnxruntime_go`.

The easiest way is `bash scripts/setup_ml.sh` from the repository root, which
downloads both this library and the model. The manual steps below do the same.

## Download

Go to: https://github.com/microsoft/onnxruntime/releases

Find the latest stable release and download:

| Platform | File to download | Rename to |
|---|---|---|
| Linux x86_64 | `onnxruntime-linux-x64-<version>.tgz` | `libonnxruntime.so` |
| macOS arm64 | `onnxruntime-osx-arm64-<version>.tgz` | `libonnxruntime.dylib` |
| macOS x86_64 | `onnxruntime-osx-x86_64-<version>.tgz` | `libonnxruntime.dylib` |

## Quick Install (Linux)

```bash
ORT_VERSION=1.21.0
wget https://github.com/microsoft/onnxruntime/releases/download/v${ORT_VERSION}/onnxruntime-linux-x64-${ORT_VERSION}.tgz
tar xzf onnxruntime-linux-x64-${ORT_VERSION}.tgz
cp onnxruntime-linux-x64-${ORT_VERSION}/lib/libonnxruntime.so.${ORT_VERSION} ./lib/face-verification/onnxruntime/libonnxruntime.so
```

## Quick Install (macOS)

```bash
ORT_VERSION=1.21.0
wget https://github.com/microsoft/onnxruntime/releases/download/v${ORT_VERSION}/onnxruntime-osx-arm64-${ORT_VERSION}.tgz
tar xzf onnxruntime-osx-arm64-${ORT_VERSION}.tgz
cp onnxruntime-osx-arm64-${ORT_VERSION}/lib/libonnxruntime.${ORT_VERSION}.dylib ./lib/face-verification/onnxruntime/libonnxruntime.dylib
```

## .env Configuration

The model is used when the app config `face_verification_mode` is `auto_onnx`. It is loaded on the first selfie, not at startup: if these files are missing, that request fails with 503 and the cause is logged.

```env
ONNX_MODEL_PATH=./lib/face-verification/models/arcface_resnet50.onnx
ONNXRUNTIME_SHARED_LIBRARY_PATH=./lib/face-verification/onnxruntime/libonnxruntime.so   # or .dylib on macOS
```
