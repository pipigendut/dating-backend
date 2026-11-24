package faceverify

import (
	"errors"
	"fmt"
	"os"
)

// Engine names a face matching engine. The face_verification_mode app config
// picks one per request (auto_onnx, auto_mock), so every engine is available
// at runtime and none is chosen at startup.
type Engine string

const (
	// EngineONNX runs the ArcFace model locally. It needs the model file and
	// the ONNX Runtime library, which are only loaded on first use.
	EngineONNX Engine = "onnx"
	// EngineMock approves every selfie (score 0.95). For development only.
	EngineMock Engine = "mock"
)

// ErrUnknownEngine is returned for an engine that is not registered.
var ErrUnknownEngine = errors.New("unknown face verification engine")

// Engines holds one provider per engine.
type Engines map[Engine]Provider

// NewEngines registers every engine. The ONNX engine is lazy: a missing model
// or runtime library only fails the requests that use it.
func NewEngines() Engines {
	return Engines{
		EngineONNX: NewLazy(newONNXFromEnv),
		EngineMock: NewMockProvider(),
	}
}

// Get returns the provider for an engine, ready to use: a lazy provider is
// loaded here, so a missing ONNX model is reported before any work is done.
func (e Engines) Get(engine Engine) (Provider, error) {
	p, ok := e[engine]
	if !ok || p == nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownEngine, engine)
	}
	if l, ok := p.(*Lazy); ok {
		if err := l.Load(); err != nil {
			return nil, fmt.Errorf("%s engine: %w", engine, err)
		}
	}
	return p, nil
}

// Close closes every engine. Engines that were never loaded do nothing.
func (e Engines) Close() error {
	var errs []error
	for _, p := range e {
		if p != nil {
			errs = append(errs, p.Close())
		}
	}
	return errors.Join(errs...)
}

// newONNXFromEnv builds the ONNX provider from ONNX_MODEL_PATH and
// ONNXRUNTIME_SHARED_LIBRARY_PATH.
func newONNXFromEnv() (Provider, error) {
	modelPath := os.Getenv("ONNX_MODEL_PATH")
	if modelPath == "" {
		modelPath = "./lib/face-verification/models/arcface_resnet50.onnx"
	}
	p, err := NewONNXProvider(modelPath, os.Getenv("ONNXRUNTIME_SHARED_LIBRARY_PATH"))
	if err != nil {
		return nil, err // a nil interface, not a nil *ONNXProvider inside one
	}
	return p, nil
}
