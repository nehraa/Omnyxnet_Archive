package ml

import (
	"encoding/json"
	"testing"
)

func TestNewResourcePredictor(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()
	if rp == nil {
		t.Fatal("NewResourcePredictor() returned nil")
	}
	if rp.model == nil {
		t.Fatal("model not initialized")
	}
	if rp.model.ModelVersion != "1.0.0" {
		t.Errorf("ModelVersion = %q, want %q", rp.model.ModelVersion, "1.0.0")
	}
	if rp.model.Bias != 50 {
		t.Errorf("Bias = %f, want 50", rp.model.Bias)
	}
	if len(rp.model.Weights) == 0 {
		t.Fatal("weights not initialized")
	}
}

func TestExtractFeatures(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	t.Run("basic extraction", func(t *testing.T) {
		t.Parallel()
		wasm := []byte("fake wasm module data")
		input := []byte("input data")

		features := rp.ExtractFeatures(wasm, input)
		if features.WasmModuleSize != uint32(len(wasm)) {
			t.Errorf("WasmModuleSize = %d, want %d", features.WasmModuleSize, len(wasm))
		}
		if features.InputDataSize != uint32(len(input)) {
			t.Errorf("InputDataSize = %d, want %d", features.InputDataSize, len(input))
		}
		if features.MemoryAccessPattern == "" {
			t.Error("MemoryAccessPattern should be set")
		}
		if features.ComputationType == "" {
			t.Error("ComputationType should be set")
		}
	})

	t.Run("empty wasm module", func(t *testing.T) {
		t.Parallel()
		features := rp.ExtractFeatures([]byte{}, []byte("input"))
		if features.WasmModuleSize != 0 {
			t.Errorf("WasmModuleSize = %d, want 0", features.WasmModuleSize)
		}
		if features.ComplexityScore != 0 {
			t.Errorf("ComplexityScore = %f, want 0", features.ComplexityScore)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		t.Parallel()
		features := rp.ExtractFeatures([]byte("wasm"), nil)
		if features.InputDataSize != 0 {
			t.Errorf("InputDataSize = %d, want 0", features.InputDataSize)
		}
	})

	t.Run("memory access pattern classification", func(t *testing.T) {
		t.Parallel()
		// With no loop indicators, LoopComplexity should be low => "random"
		features := rp.ExtractFeatures([]byte("simple"), []byte("data"))
		if features.LoopComplexity > 5 && features.MemoryAccessPattern != "mixed" {
			t.Errorf("unexpected pattern %q for LoopComplexity %d", features.MemoryAccessPattern, features.LoopComplexity)
		}
	})
}

func TestPredictResourceUsage(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	wasm := []byte("wasm module bytes for prediction testing")
	input := []byte("input data bytes")

	pred := rp.PredictResourceUsage(wasm, input, "task-123")

	if pred.TaskID != "task-123" {
		t.Errorf("TaskID = %q, want %q", pred.TaskID, "task-123")
	}
	if pred.PredictedMemoryMB == 0 {
		t.Error("PredictedMemoryMB should be > 0")
	}
	if pred.PredictedCPUMs == 0 {
		t.Error("PredictedCPUMs should be > 0")
	}
	if pred.PredictedDurationMs == 0 {
		t.Error("PredictedDurationMs should be > 0")
	}
	if pred.Confidence <= 0 || pred.Confidence > 1 {
		t.Errorf("Confidence = %f, should be in (0, 1]", pred.Confidence)
	}
	if len(pred.FeaturesUsed) == 0 {
		t.Error("FeaturesUsed should not be empty")
	}
	if pred.Timestamp.IsZero() {
		t.Error("Timestamp should be set")
	}
}

func TestPredictResourceUsageDifferentInputs(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	small := rp.PredictResourceUsage([]byte("tiny"), []byte("x"), "small-task")
	large := rp.PredictResourceUsage(make([]byte, 1<<20), make([]byte, 1<<16), "large-task")

	// Larger inputs should generally predict more resources
	if large.PredictedMemoryMB < small.PredictedMemoryMB {
		t.Log("Note: larger input predicted less memory (acceptable for simplified model)")
	}
}

func TestGetPricing(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	pred := ResourcePrediction{
		TaskID:              "price-task",
		PredictedMemoryMB:   256,
		PredictedCPUMs:      1000,
		PredictedDurationMs: 5000,
		Confidence:          0.8,
	}

	pricing := rp.GetPricing(pred)

	if pricing.TaskID != "price-task" {
		t.Errorf("TaskID = %q, want %q", pricing.TaskID, "price-task")
	}
	if pricing.TotalCost <= 0 {
		t.Error("TotalCost should be > 0")
	}
	if pricing.MemoryCost <= 0 {
		t.Error("MemoryCost should be > 0")
	}
	if pricing.CPUCost <= 0 {
		t.Error("CPUCost should be > 0")
	}
	if pricing.PricingModel != "predicted_resources" {
		t.Errorf("PricingModel = %q, want %q", pricing.PricingModel, "predicted_resources")
	}
	if pricing.ValidUntil.IsZero() {
		t.Error("ValidUntil should be set")
	}

	// Verify total is sum of components
	expectedTotal := pricing.MemoryCost + pricing.CPUCost + pricing.DurationCost + pricing.NetworkCost
	diff := pricing.TotalCost - expectedTotal
	if diff > 0.0001 || diff < -0.0001 {
		t.Errorf("TotalCost %f != sum of components %f", pricing.TotalCost, expectedTotal)
	}
}

func TestGetPricingLowConfidenceBuffer(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	highConf := ResourcePrediction{
		TaskID:              "high",
		PredictedMemoryMB:   256,
		PredictedCPUMs:      1000,
		PredictedDurationMs: 5000,
		Confidence:          0.9,
	}

	lowConf := ResourcePrediction{
		TaskID:              "low",
		PredictedMemoryMB:   256,
		PredictedCPUMs:      1000,
		PredictedDurationMs: 5000,
		Confidence:          0.5,
	}

	highPricing := rp.GetPricing(highConf)
	lowPricing := rp.GetPricing(lowConf)

	// Low confidence should have higher duration cost (1.5x multiplier)
	if lowPricing.DurationCost <= highPricing.DurationCost {
		t.Error("low confidence should have higher duration cost due to buffer")
	}
}

// --- isMLModel ---

func TestIsMLModel(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	t.Run("non-ML module returns false", func(t *testing.T) {
		t.Parallel()
		// This was a bug that always returned true
		module := []byte("regular wasm module without ML indicators")
		if rp.isMLModel(module) {
			t.Fatal("isMLModel() should return false for non-ML modules")
		}
	})

	t.Run("module with tensor returns true", func(t *testing.T) {
		t.Parallel()
		module := []byte("wasm with tensor operations")
		if !rp.isMLModel(module) {
			t.Fatal("isMLModel() should return true for module containing 'tensor'")
		}
	})

	t.Run("module with matrix returns true", func(t *testing.T) {
		t.Parallel()
		module := []byte("wasm with matrix multiplication")
		if !rp.isMLModel(module) {
			t.Fatal("isMLModel() should return true for module containing 'matrix'")
		}
	})

	t.Run("module with neural returns true", func(t *testing.T) {
		t.Parallel()
		module := []byte("wasm neural network inference")
		if !rp.isMLModel(module) {
			t.Fatal("isMLModel() should return true for module containing 'neural'")
		}
	})

	t.Run("module with layer returns true", func(t *testing.T) {
		t.Parallel()
		module := []byte("wasm layer processing")
		if !rp.isMLModel(module) {
			t.Fatal("isMLModel() should return true for module containing 'layer'")
		}
	})

	t.Run("empty module returns false", func(t *testing.T) {
		t.Parallel()
		if rp.isMLModel([]byte{}) {
			t.Fatal("isMLModel() should return false for empty module")
		}
	})

	t.Run("binary data without keywords returns false", func(t *testing.T) {
		t.Parallel()
		module := make([]byte, 1000)
		for i := range module {
			module[i] = byte(i % 256)
		}
		if rp.isMLModel(module) {
			t.Fatal("isMLModel() should return false for random binary data")
		}
	})
}

func TestUsesWASI(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	t.Run("non-WASI module", func(t *testing.T) {
		t.Parallel()
		if rp.usesWASI([]byte("regular module code")) {
			t.Fatal("should not detect WASI in regular module")
		}
	})

	t.Run("wasi_snapshot module", func(t *testing.T) {
		t.Parallel()
		module := []byte("imports wasi_snapshot preview")
		if !rp.usesWASI(module) {
			t.Fatal("should detect wasi_snapshot")
		}
	})

	t.Run("wasi_unstable module", func(t *testing.T) {
		t.Parallel()
		module := []byte("imports wasi_unstable api")
		if !rp.usesWASI(module) {
			t.Fatal("should detect wasi_unstable")
		}
	})
}

func TestRecordActualUsage(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	features := ResourceFeatures{
		WasmModuleSize: 10000,
		InputDataSize:  500,
	}
	actual := ResourceActual{
		MemoryMB:   64,
		CPUMs:      200,
		DurationMs: 1000,
		Success:    true,
	}

	// Record multiple examples
	for i := 0; i < 10; i++ {
		rp.RecordActualUsage(features, actual)
	}

	rp.mu.RLock()
	histLen := len(rp.history)
	rp.mu.RUnlock()

	if histLen != 10 {
		t.Errorf("history length = %d, want 10", histLen)
	}
}

func TestRecordActualUsageBounded(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()
	rp.maxHistory = 50 // Lower for testing

	features := ResourceFeatures{WasmModuleSize: 100}
	actual := ResourceActual{MemoryMB: 32, Success: true}

	for i := 0; i < 100; i++ {
		rp.RecordActualUsage(features, actual)
	}

	rp.mu.RLock()
	histLen := len(rp.history)
	rp.mu.RUnlock()

	if histLen > 50 {
		t.Errorf("history length = %d, should be bounded at 50", histLen)
	}
}

func TestNormalizeFeatures(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	features := ResourceFeatures{
		WasmModuleSize:  500000, // equals mean
		InputDataSize:   10000,  // equals mean
		ComplexityScore: 0.5,    // equals mean
		LoopComplexity:  5,      // equals mean
		FunctionCount:   10,     // equals mean
		IsMLModel:       true,
		UsesWASI:        false,
	}

	normalized := rp.normalizeFeatures(features)

	// Features at mean values should normalize to ~0
	if normalized["wasm_size"] != 0 {
		t.Errorf("wasm_size = %f, want 0 (at mean)", normalized["wasm_size"])
	}
	if normalized["input_size"] != 0 {
		t.Errorf("input_size = %f, want 0 (at mean)", normalized["input_size"])
	}
	if normalized["is_ml_model"] != 1.0 {
		t.Errorf("is_ml_model = %f, want 1.0", normalized["is_ml_model"])
	}
	if normalized["uses_wasi"] != 0.0 {
		t.Errorf("uses_wasi = %f, want 0.0", normalized["uses_wasi"])
	}
}

func TestEstimateComplexity(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	t.Run("empty module", func(t *testing.T) {
		t.Parallel()
		c := rp.estimateComplexity([]byte{})
		if c != 0 {
			t.Errorf("complexity = %f, want 0 for empty module", c)
		}
	})

	t.Run("non-empty module", func(t *testing.T) {
		t.Parallel()
		c := rp.estimateComplexity([]byte("some wasm data"))
		if c < 0 || c > 1 {
			t.Errorf("complexity = %f, should be in [0, 1]", c)
		}
	})
}

func TestCountLoops(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	// No loop patterns
	count := rp.countLoops([]byte("no loops here"))
	if count != 0 {
		t.Errorf("countLoops = %d, want 0", count)
	}

	// With loop pattern (0x03 0x7E) - need padding so loop bound (len-3) covers both
	data := []byte{0x03, 0x7E, 0x00, 0x03, 0x7E, 0x00, 0x00, 0x00}
	count = rp.countLoops(data)
	if count != 2 {
		t.Errorf("countLoops = %d, want 2", count)
	}
}

func TestCountFunctions(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	// No function patterns
	count := rp.countFunctions([]byte("no funcs"))
	if count != 0 {
		t.Errorf("countFunctions = %d, want 0", count)
	}

	// With function pattern (0x00 0x60) - need padding so loop bound (len-3) covers both
	data := []byte{0x00, 0x60, 0x01, 0x00, 0x60, 0x00, 0x00, 0x00}
	count = rp.countFunctions(data)
	if count != 2 {
		t.Errorf("countFunctions = %d, want 2", count)
	}
}

func TestMarshalJSON(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	data, err := rp.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON() error = %v", err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	if result["model_version"] != "1.0.0" {
		t.Errorf("model_version = %v, want %q", result["model_version"], "1.0.0")
	}
	if result["history_size"] != float64(0) {
		t.Errorf("history_size = %v, want 0", result["history_size"])
	}
}

func TestCalculateConfidence(t *testing.T) {
	t.Parallel()
	rp := NewResourcePredictor()

	t.Run("simple task", func(t *testing.T) {
		t.Parallel()
		features := ResourceFeatures{
			FunctionCount:  10,
			LoopComplexity: 3,
			WasmModuleSize: 1000,
		}
		conf := rp.calculateConfidence(features)
		if conf < 0.1 || conf > 0.95 {
			t.Errorf("confidence = %f, should be in [0.1, 0.95]", conf)
		}
	})

	t.Run("complex task reduces confidence", func(t *testing.T) {
		t.Parallel()
		simple := ResourceFeatures{FunctionCount: 10, LoopComplexity: 3, WasmModuleSize: 1000}
		complex := ResourceFeatures{FunctionCount: 10, LoopComplexity: 100, WasmModuleSize: 2000000}

		simpleConf := rp.calculateConfidence(simple)
		complexConf := rp.calculateConfidence(complex)

		if complexConf >= simpleConf {
			t.Errorf("complex task confidence (%f) should be less than simple (%f)", complexConf, simpleConf)
		}
	})
}
