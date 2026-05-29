package ml

import (
	"crypto/sha256"
	"encoding/json"
	"math"
	"sync"
	"time"
)

// ResourcePrediction represents predicted resource usage for a task
type ResourcePrediction struct {
	TaskID              string
	PredictedMemoryMB   uint32
	PredictedCPUMs      uint64
	PredictedDurationMs uint64
	Confidence          float64
	FeaturesUsed        []string
	Timestamp           time.Time
}

// ResourceFeatures represents extracted features for prediction
type ResourceFeatures struct {
	WasmModuleSize      uint32
	InputDataSize       uint32
	ComplexityScore     float64
	MemoryAccessPattern string
	ComputationType     string
	IsMLModel           bool
	UsesWASI            bool
	LoopComplexity      uint32
	FunctionCount       uint32
}

// ResourcePredictor predicts resource usage for tasks
type ResourcePredictor struct {
	mu            sync.RWMutex
	model         *ResourcePredictionModel
	history       []TrainingExample
	maxHistory    int
	minConfidence float64
}

// ResourcePredictionModel represents the ML model
type ResourcePredictionModel struct {
	Weights      map[string]float64
	Bias         float64
	FeatureMeans map[string]float64
	FeatureStds  map[string]float64
	ModelVersion string
	TrainedAt    time.Time
}

// TrainingExample represents a training data point
type TrainingExample struct {
	Features ResourceFeatures
	Actual   ResourceActual
}

// ResourceActual represents actual resource usage
type ResourceActual struct {
	MemoryMB   uint32
	CPUMs      uint64
	DurationMs uint64
	Success    bool
}

// NewResourcePredictor creates a new resource predictor
func NewResourcePredictor() *ResourcePredictor {
	// Initialize with default weights (pre-trained simulation)
	weights := map[string]float64{
		"wasm_size":       0.15,
		"input_size":      0.08,
		"complexity":      0.35,
		"loop_complexity": 0.25,
		"function_count":  0.10,
		"is_ml_model":     0.05,
		"uses_wasi":       0.02,
	}

	featureMeans := map[string]float64{
		"wasm_size":       500000,
		"input_size":      10000,
		"complexity":      0.5,
		"loop_complexity": 5,
		"function_count":  10,
	}

	featureStds := map[string]float64{
		"wasm_size":       300000,
		"input_size":      50000,
		"complexity":      0.3,
		"loop_complexity": 10,
		"function_count":  15,
	}

	model := &ResourcePredictionModel{
		Weights:      weights,
		Bias:         50,
		FeatureMeans: featureMeans,
		FeatureStds:  featureStds,
		ModelVersion: "1.0.0",
		TrainedAt:    time.Now(),
	}

	return &ResourcePredictor{
		model:         model,
		history:       make([]TrainingExample, 0),
		maxHistory:    10000,
		minConfidence: 0.5,
	}
}

// ExtractFeatures extracts features from WASM module and input
func (rp *ResourcePredictor) ExtractFeatures(wasmModule, inputData []byte) ResourceFeatures {
	features := ResourceFeatures{
		WasmModuleSize:  uint32(len(wasmModule)),
		InputDataSize:   uint32(len(inputData)),
		ComplexityScore: rp.estimateComplexity(wasmModule),
		LoopComplexity:  rp.countLoops(wasmModule),
		FunctionCount:   rp.countFunctions(wasmModule),
		IsMLModel:       rp.isMLModel(wasmModule),
		UsesWASI:        rp.usesWASI(wasmModule),
	}

	// Classify memory access pattern
	if features.LoopComplexity > 20 {
		features.MemoryAccessPattern = "sequential"
	} else if features.LoopComplexity > 5 {
		features.MemoryAccessPattern = "mixed"
	} else {
		features.MemoryAccessPattern = "random"
	}

	// Classify computation type
	if features.IsMLModel {
		features.ComputationType = "ml_inference"
	} else if features.ComputationType == "" {
		features.ComputationType = "general"
	}

	return features
}

// PredictResourceUsage predicts resource usage for a task
func (rp *ResourcePredictor) PredictResourceUsage(wasmModule, inputData []byte, taskID string) ResourcePrediction {
	features := rp.ExtractFeatures(wasmModule, inputData)

	// Normalize features
	normalized := rp.normalizeFeatures(features)

	// Make prediction
	memoryPrediction := rp.predictMemory(normalized)
	cpuPrediction := rp.predictCPU(normalized)
	durationPrediction := rp.predictDuration(normalized)

	// Calculate confidence based on feature quality
	confidence := rp.calculateConfidence(features)

	return ResourcePrediction{
		TaskID:              taskID,
		PredictedMemoryMB:   memoryPrediction,
		PredictedCPUMs:      cpuPrediction,
		PredictedDurationMs: durationPrediction,
		Confidence:          confidence,
		FeaturesUsed:        []string{"wasm_size", "input_size", "complexity", "loop_complexity", "function_count"},
		Timestamp:           time.Now(),
	}
}

// RecordActualUsage records actual resource usage for training
func (rp *ResourcePredictor) RecordActualUsage(features ResourceFeatures, actual ResourceActual) {
	example := TrainingExample{
		Features: features,
		Actual:   actual,
	}

	rp.mu.Lock()
	defer rp.mu.Unlock()

	rp.history = append(rp.history, example)

	// Keep history bounded
	if len(rp.history) > rp.maxHistory {
		rp.history = rp.history[len(rp.history)-rp.maxHistory:]
	}

	// Retrain if enough new examples
	if len(rp.history)%100 == 0 {
		go rp.retrain()
	}
}

// GetPricing calculates task pricing based on predicted resources
func (rp *ResourcePredictor) GetPricing(prediction ResourcePrediction) Pricing {
	// Base price per MB of memory
	baseMemoryPrice := 0.001 // $0.001 per MB

	// Base price per ms of CPU
	baseCPUPrice := 0.0001 // $0.0001 per ms

	// Duration multiplier based on confidence
	durationMultiplier := 1.0
	if prediction.Confidence < 0.7 {
		durationMultiplier = 1.5 // Add buffer for uncertain predictions
	}

	memoryCost := float64(prediction.PredictedMemoryMB) * baseMemoryPrice
	cpuCost := float64(prediction.PredictedCPUMs) * baseCPUPrice
	durationCost := float64(prediction.PredictedDurationMs) * baseCPUPrice * durationMultiplier

	// Network costs (estimated based on input/output size)
	networkCost := 0.0001 // Base network cost

	totalCost := memoryCost + cpuCost + durationCost + networkCost

	return Pricing{
		TaskID:       prediction.TaskID,
		MemoryCost:   memoryCost,
		CPUCost:      cpuCost,
		DurationCost: durationCost,
		NetworkCost:  networkCost,
		TotalCost:    totalCost,
		Confidence:   prediction.Confidence,
		PricingModel: "predicted_resources",
		ValidUntil:   time.Now().Add(5 * time.Minute),
	}
}

// Pricing represents task pricing information
type Pricing struct {
	TaskID       string
	MemoryCost   float64
	CPUCost      float64
	DurationCost float64
	NetworkCost  float64
	TotalCost    float64
	Confidence   float64
	PricingModel string
	ValidUntil   time.Time
}

func (rp *ResourcePredictor) estimateComplexity(wasmModule []byte) float64 {
	if len(wasmModule) == 0 {
		return 0
	}

	// Simplified complexity estimation
	// In production, this would analyze the WASM bytecode
	hash := sha256.Sum256(wasmModule)
	complexity := float64(hash[0]) / 255.0

	return complexity
}

func (rp *ResourcePredictor) countLoops(wasmModule []byte) uint32 {
	// Simplified loop counting
	// Look for common loop patterns in WASM
	count := uint32(0)
	for i := 0; i < len(wasmModule)-3; i++ {
		// Look for loop instructions (simplified)
		if wasmModule[i] == 0x03 && wasmModule[i+1] == 0x7E { // loop
			count++
		}
	}
	return count
}

func (rp *ResourcePredictor) countFunctions(wasmModule []byte) uint32 {
	// Simplified function counting
	count := uint32(0)
	for i := 0; i < len(wasmModule)-3; i++ {
		// Look for function definitions (simplified)
		if wasmModule[i] == 0x00 && wasmModule[i+1] == 0x60 { // func
			count++
		}
	}
	return count
}

func (rp *ResourcePredictor) isMLModel(wasmModule []byte) bool {
	// Check for common ML patterns
	mlIndicators := [][]byte{
		[]byte("tensor"),
		[]byte("matrix"),
		[]byte("neural"),
		[]byte("layer"),
	}

	for _, indicator := range mlIndicators {
		for i := 0; i <= len(wasmModule)-len(indicator); i++ {
			found := true
			for j := range indicator {
				if wasmModule[i+j] != indicator[j] {
					found = false
					break
				}
			}
			if found {
				return true
			}
		}
	}

	return false
}

func (rp *ResourcePredictor) usesWASI(wasmModule []byte) bool {
	wasiIndicators := [][]byte{
		[]byte("wasi_snapshot"),
		[]byte("wasi_unstable"),
	}

	for _, indicator := range wasiIndicators {
		for i := 0; i < len(wasmModule)-len(indicator); i++ {
			found := true
			for j := range indicator {
				if wasmModule[i+j] != indicator[j] {
					found = false
					break
				}
			}
			if found {
				return true
			}
		}
	}

	return false
}

func (rp *ResourcePredictor) normalizeFeatures(features ResourceFeatures) map[string]float64 {
	normalized := make(map[string]float64)

	normalized["wasm_size"] = (float64(features.WasmModuleSize) - rp.model.FeatureMeans["wasm_size"]) / rp.model.FeatureStds["wasm_size"]
	normalized["input_size"] = (float64(features.InputDataSize) - rp.model.FeatureMeans["input_size"]) / rp.model.FeatureStds["input_size"]
	normalized["complexity"] = (features.ComplexityScore - rp.model.FeatureMeans["complexity"]) / rp.model.FeatureStds["complexity"]
	normalized["loop_complexity"] = (float64(features.LoopComplexity) - rp.model.FeatureMeans["loop_complexity"]) / rp.model.FeatureStds["loop_complexity"]
	normalized["function_count"] = (float64(features.FunctionCount) - rp.model.FeatureMeans["function_count"]) / rp.model.FeatureStds["function_count"]

	if features.IsMLModel {
		normalized["is_ml_model"] = 1.0
	} else {
		normalized["is_ml_model"] = 0.0
	}

	if features.UsesWASI {
		normalized["uses_wasi"] = 1.0
	} else {
		normalized["uses_wasi"] = 0.0
	}

	return normalized
}

func (rp *ResourcePredictor) predictMemory(normalized map[string]float64) uint32 {
	prediction := rp.model.Bias

	for feature, weight := range rp.model.Weights {
		if val, ok := normalized[feature]; ok {
			prediction += weight * val
		}
	}

	memoryMB := uint32(math.Max(16, math.Round(prediction)))
	return memoryMB
}

func (rp *ResourcePredictor) predictCPU(normalized map[string]float64) uint64 {
	// CPU prediction is based on complexity and loop count
	baseCPU := 10.0 // Base CPU cycles

	complexityWeight := rp.model.Weights["complexity"]
	loopWeight := rp.model.Weights["loop_complexity"]

	cpu := baseCPU
	if val, ok := normalized["complexity"]; ok {
		cpu += complexityWeight * val * 1000
	}
	if val, ok := normalized["loop_complexity"]; ok {
		cpu += loopWeight * val * 100
	}

	return uint64(math.Max(1, math.Round(cpu)))
}

func (rp *ResourcePredictor) predictDuration(normalized map[string]float64) uint64 {
	// Duration in milliseconds
	baseDuration := 100.0

	functionWeight := rp.model.Weights["function_count"]
	wasmSizeWeight := rp.model.Weights["wasm_size"]

	duration := baseDuration
	if val, ok := normalized["function_count"]; ok {
		duration += functionWeight * val * 50
	}
	if val, ok := normalized["wasm_size"]; ok {
		duration += wasmSizeWeight * val * 100
	}

	return uint64(math.Max(10, math.Round(duration)))
}

func (rp *ResourcePredictor) calculateConfidence(features ResourceFeatures) float64 {
	// Calculate confidence based on feature quality
	confidence := 0.8 // Base confidence

	// Lower confidence for complex tasks
	if features.LoopComplexity > 50 {
		confidence -= 0.2
	}

	// Lower confidence for very large modules
	if features.WasmModuleSize > 1000000 {
		confidence -= 0.1
	}

	// Higher confidence for well-understood patterns
	if features.FunctionCount > 1 && features.FunctionCount < 100 {
		confidence += 0.1
	}

	return math.Max(0.1, math.Min(0.95, confidence))
}

func (rp *ResourcePredictor) retrain() {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	// Simple online learning - update weights based on recent examples
	// In production, this would be more sophisticated
	recentExamples := rp.history[len(rp.history)-100:]
	if len(recentExamples) < 10 {
		return
	}

	// Calculate average errors
	var memoryError, cpuError, durationError float64

	for _, example := range recentExamples {
		// Simple error calculation
		memoryError += float64(example.Actual.MemoryMB)
		cpuError += float64(example.Actual.CPUMs)
		durationError += float64(example.Actual.DurationMs)
	}

	memoryError /= float64(len(recentExamples))
	cpuError /= float64(len(recentExamples))
	durationError /= float64(len(recentExamples))

	// Adjust weights slightly based on errors (learning rate = 0.01)
	learningRate := 0.01
	rp.model.Bias += learningRate * (memoryError - rp.model.Bias)

	rp.model.TrainedAt = time.Now()
}

// MarshalJSON implements custom JSON marshaling
func (rp *ResourcePredictor) MarshalJSON() ([]byte, error) {
	rp.mu.RLock()
	defer rp.mu.RUnlock()

	return json.Marshal(map[string]interface{}{
		"model_version": rp.model.ModelVersion,
		"trained_at":    rp.model.TrainedAt,
		"history_size":  len(rp.history),
	})
}
