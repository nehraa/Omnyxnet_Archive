# CMakeLists.txt — Android NDK build for OmnyxNet JNI bridge
#
# Compiles omnyxnet_jni.cpp into libomnyxnet_jni.so and links it against the
# pre-built Rust backend library libomnyxnet_backend.so.
#
# The Rust library is built with cargo-ndk:
#   cargo ndk -t arm64-v8a -t x86_64 -o app/src/main/jniLibs build --release
#
# Requirement 23.1: Rust handles all file I/O, RAM management, encryption.

cmake_minimum_required(VERSION 3.22.1)
project(omnyxnet_jni)

set(CMAKE_CXX_STANDARD 17)

# ── JNI bridge source ─────────────────────────────────────────────────────────
add_library(
    omnyxnet_jni
    SHARED
    omnyxnet_jni.cpp
)

# ── Pre-built Rust backend ────────────────────────────────────────────────────
# libomnyxnet_backend.so is placed in jniLibs/${ANDROID_ABI}/ by cargo-ndk.
add_library(omnyxnet_backend SHARED IMPORTED)
set_target_properties(
    omnyxnet_backend PROPERTIES
    IMPORTED_LOCATION
        "${CMAKE_CURRENT_SOURCE_DIR}/../jniLibs/${ANDROID_ABI}/libomnyxnet_backend.so"
)

# ── Android system libraries ──────────────────────────────────────────────────
find_library(log-lib log)

# ── Link ──────────────────────────────────────────────────────────────────────
target_link_libraries(
    omnyxnet_jni
    omnyxnet_backend
    ${log-lib}
)
