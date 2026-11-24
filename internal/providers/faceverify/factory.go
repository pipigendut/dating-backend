package faceverify

import (
	"fmt"
	"os"
)

// NewProvider returns the configured provider based on an environment variable
func NewProvider() (Provider, error) {
	providerType := os.Getenv("FACE_VERIFICATION_PROVIDER")
	if providerType == "" {
		providerType = "mock" // Default to mock for development
	}

	switch providerType {
	case "mock":
		return NewMockProvider(), nil
	case "aws":
		// return NewAWSProvider(), nil
		return nil, fmt.Errorf("aws provider not yet implemented")
	case "onnx":
		modelPath := os.Getenv("ONNX_MODEL_PATH")
		if modelPath == "" {
			modelPath = "./lib/face-verification/models/arcface_resnet50.onnx"
		}
		libPath := os.Getenv("ONNXRUNTIME_SHARED_LIBRARY_PATH")
		p, err := NewONNXProvider(modelPath, libPath)
		if err != nil {
			return nil, err // a nil interface, not a nil *ONNXProvider inside one
		}
		return p, nil
	default:
		return NewMockProvider(), nil
	}
}
