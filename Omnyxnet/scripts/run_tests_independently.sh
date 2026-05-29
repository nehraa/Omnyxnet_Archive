#!/bin/bash
# =============================================================================
# Independent Test Runner - Runs Each Test in Isolation
# =============================================================================
# This script runs each test file independently to ensure clean test isolation
# and identifies individual test failures.
#
# Usage:
#   ./scripts/run_tests_independently.sh [--verbose] [--skip-python-deps]
#
# Options:
#   --verbose         Show detailed output for each test
#   --skip-python-deps   Skip installing Python dependencies
# =============================================================================

set -o pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PYTHON_DIR="$PROJECT_ROOT/python"
TESTS_DIR="$PROJECT_ROOT/tests"
LOG_DIR="/tmp/omnyxnet-test-logs"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
NC='\033[0m' # No Color

# Test counters
TOTAL_TESTS=0
PASSED_TESTS=0
FAILED_TESTS=0
SKIPPED_TESTS=0
TIMEOUT_TESTS=0

# Options
VERBOSE=false
SKIP_DEPS=false
TEST_TIMEOUT=60  # Default timeout in seconds

# Parse arguments using while loop with shift
while [[ $# -gt 0 ]]; do
    case $1 in
        --verbose|-v)
            VERBOSE=true
            ;;
        --skip-python-deps)
            SKIP_DEPS=true
            ;;
        --timeout=*)
            TEST_TIMEOUT="${1#*=}"
            ;;
        *)
            # Unknown option - ignore
            ;;
    esac
    shift
done

# Create log directory
mkdir -p "$LOG_DIR"
SUMMARY_FILE="$LOG_DIR/summary.txt"

echo "=================================================="
echo "INDEPENDENT TEST RUNNER"
echo "=================================================="
echo "Project Root: $PROJECT_ROOT"
echo "Tests Dir:    $TESTS_DIR"
echo "Log Dir:      $LOG_DIR"
echo "Timeout:      ${TEST_TIMEOUT}s per test"
echo "=================================================="
echo ""

# Write header to summary file
echo "Test Run: $(date)" > "$SUMMARY_FILE"
echo "====================" >> "$SUMMARY_FILE"
echo "" >> "$SUMMARY_FILE"

# Install Python dependencies if needed
if [ "$SKIP_DEPS" != true ]; then
    echo -e "${CYAN}Installing Python dependencies...${NC}"
    PIP_LOG="$LOG_DIR/pip_install.log"
    if pip install pycapnp click pyyaml pytest numpy > "$PIP_LOG" 2>&1; then
        echo -e "${GREEN}Dependencies installed successfully${NC}"
    else
        echo -e "${RED}Failed to install some dependencies. See: $PIP_LOG${NC}"
        # Show last 10 lines of error
        tail -10 "$PIP_LOG" | sed 's/^/  /'
    fi
    echo ""
fi

# Function to run a single test file
run_test() {
    local test_path="$1"
    local test_name=$(basename "$test_path")
    local log_file="$LOG_DIR/${test_name}.log"
    
    # Skip tests that require running infrastructure (Go node, Rust node, etc.)
    # These tests should be run via their wrapper scripts or in E2E CI
    local INFRA_TESTS="test_rpc.py test_ces_wiring.py test_p2p_streaming.py"
    if echo "$INFRA_TESTS" | grep -qw "$test_name"; then
        # Run via wrapper script if it exists, otherwise skip
        local wrapper_script=""
        case "$test_name" in
            "test_ces_wiring.py") wrapper_script="$TESTS_DIR/ces/test_ces_simple.sh" ;;
        esac
        
        if [ -n "$wrapper_script" ] && [ -f "$wrapper_script" ]; then
            # Run the wrapper instead
            test_path="$wrapper_script"
            test_name=$(basename "$wrapper_script")
            log_file="$LOG_DIR/${test_name}.log"
            echo -n -e "${YELLOW}(via wrapper)${NC} "
        else
            TOTAL_TESTS=$((TOTAL_TESTS + 1))
            echo -n -e "${BLUE}[$TOTAL_TESTS]${NC} Testing: $test_name ... "
            echo -e "${CYAN}SKIPPED${NC} (requires running Go node)"
            SKIPPED_TESTS=$((SKIPPED_TESTS + 1))
            echo "SKIPPED: $test_name (requires running Go node)" >> "$SUMMARY_FILE"
            return
        fi
    fi
    
    TOTAL_TESTS=$((TOTAL_TESTS + 1))
    
    echo -n -e "${BLUE}[$TOTAL_TESTS]${NC} Testing: $test_name ... "
    
    # Determine how to run the test
    local exit_code=0
    
    if [[ "$test_name" == *.py ]]; then
        # Python test
        if timeout "$TEST_TIMEOUT" python3 "$test_path" > "$log_file" 2>&1; then
            exit_code=0
        else
            exit_code=$?
        fi
    elif [[ "$test_name" == *.sh ]]; then
        # Shell script test
        chmod +x "$test_path"
        if timeout "$TEST_TIMEOUT" bash "$test_path" > "$log_file" 2>&1; then
            exit_code=0
        else
            exit_code=$?
        fi
    else
        echo -e "${YELLOW}SKIPPED${NC} (unknown type)"
        SKIPPED_TESTS=$((SKIPPED_TESTS + 1))
        echo "SKIPPED: $test_name (unknown type)" >> "$SUMMARY_FILE"
        return
    fi
    
    # Check result
    if [ $exit_code -eq 0 ]; then
        echo -e "${GREEN}PASSED${NC}"
        PASSED_TESTS=$((PASSED_TESTS + 1))
        echo "PASSED: $test_name" >> "$SUMMARY_FILE"
    elif [ $exit_code -eq 124 ]; then
        echo -e "${YELLOW}TIMEOUT${NC} (>${TEST_TIMEOUT}s)"
        TIMEOUT_TESTS=$((TIMEOUT_TESTS + 1))
        echo "TIMEOUT: $test_name" >> "$SUMMARY_FILE"
    else
        echo -e "${RED}FAILED${NC} (exit code: $exit_code)"
        FAILED_TESTS=$((FAILED_TESTS + 1))
        echo "FAILED: $test_name (exit code: $exit_code)" >> "$SUMMARY_FILE"
        
        if [ "$VERBOSE" = true ]; then
            echo -e "${YELLOW}  Log output:${NC}"
            tail -10 "$log_file" | sed 's/^/    /'
        fi
    fi
}

# Run Python CLI tests first (verify CLI is working)
echo -e "${YELLOW}=== PYTHON CLI TESTS ===${NC}"

cd "$PYTHON_DIR" || exit 1

# Test CLI help commands
for cmd in "" "streaming" "chat" "compute" "video" "voice" "ai" "dcdn" "test" "security" "echat" "ml"; do
    test_name="cli_help_${cmd:-main}"
    TOTAL_TESTS=$((TOTAL_TESTS + 1))
    echo -n -e "${BLUE}[$TOTAL_TESTS]${NC} Testing: $test_name ... "
    log_file="$LOG_DIR/${test_name}.log"
    
    if [ -z "$cmd" ]; then
        if python3 main.py --help > "$log_file" 2>&1; then
            echo -e "${GREEN}PASSED${NC}"
            PASSED_TESTS=$((PASSED_TESTS + 1))
            echo "PASSED: $test_name" >> "$SUMMARY_FILE"
        else
            echo -e "${RED}FAILED${NC}"
            FAILED_TESTS=$((FAILED_TESTS + 1))
            echo "FAILED: $test_name" >> "$SUMMARY_FILE"
        fi
    else
        if python3 main.py $cmd --help > "$log_file" 2>&1; then
            echo -e "${GREEN}PASSED${NC}"
            PASSED_TESTS=$((PASSED_TESTS + 1))
            echo "PASSED: $test_name" >> "$SUMMARY_FILE"
        else
            echo -e "${RED}FAILED${NC}"
            FAILED_TESTS=$((FAILED_TESTS + 1))
            echo "FAILED: $test_name" >> "$SUMMARY_FILE"
        fi
    fi
done

echo ""

# Run test files from tests directory
echo -e "${YELLOW}=== TEST FILES ===${NC}"

cd "$PROJECT_ROOT" || exit 1

# Find and run test files (excluding subdirectories initially)
for test_file in "$TESTS_DIR"/test_*.py "$TESTS_DIR"/test_*.sh; do
    if [ -f "$test_file" ]; then
        run_test "$test_file"
    fi
done

echo ""

# Run tests in subdirectories
for subdir in ces communication compute integration streaming; do
    if [ -d "$TESTS_DIR/$subdir" ]; then
        echo -e "${YELLOW}=== $subdir TESTS ===${NC}"
        for test_file in "$TESTS_DIR/$subdir"/test_*.py "$TESTS_DIR/$subdir"/test_*.sh; do
            if [ -f "$test_file" ]; then
                run_test "$test_file"
            fi
        done
        echo ""
    fi
done

# Print summary
echo ""
echo "=================================================="
echo "TEST RESULTS SUMMARY"
echo "=================================================="
echo -e "Total Tests:   ${BLUE}$TOTAL_TESTS${NC}"
echo -e "Passed:        ${GREEN}$PASSED_TESTS${NC}"
echo -e "Failed:        ${RED}$FAILED_TESTS${NC}"
echo -e "Timeout:       ${YELLOW}$TIMEOUT_TESTS${NC}"
echo -e "Skipped:       ${CYAN}$SKIPPED_TESTS${NC}"
echo "=================================================="
echo ""
echo "Detailed logs: $LOG_DIR"
echo "Summary file:  $SUMMARY_FILE"

# Write final summary
echo "" >> "$SUMMARY_FILE"
echo "====================" >> "$SUMMARY_FILE"
echo "TOTAL: $TOTAL_TESTS" >> "$SUMMARY_FILE"
echo "PASSED: $PASSED_TESTS" >> "$SUMMARY_FILE"
echo "FAILED: $FAILED_TESTS" >> "$SUMMARY_FILE"
echo "TIMEOUT: $TIMEOUT_TESTS" >> "$SUMMARY_FILE"
echo "SKIPPED: $SKIPPED_TESTS" >> "$SUMMARY_FILE"

# Exit with appropriate code
if [ $FAILED_TESTS -eq 0 ] && [ $TIMEOUT_TESTS -eq 0 ]; then
    echo -e "${GREEN}✅ ALL TESTS PASSED!${NC}"
    exit 0
else
    echo -e "${RED}❌ SOME TESTS FAILED OR TIMED OUT${NC}"
    exit 1
fi
