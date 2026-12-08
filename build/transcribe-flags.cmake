# Set the compiler flags inside CMake so Windows PowerShell cannot strip the
# inner quotes around a checkout path containing spaces. This file is used on
# the fixed MSVC x64 native build only.
cmake_path(NATIVE_PATH CMAKE_SOURCE_DIR source_path)
cmake_path(NATIVE_PATH CMAKE_BINARY_DIR build_path)
set(common "/utf-8 /DWIN32 /D_WINDOWS /W3 /experimental:deterministic /pathmap:\"${source_path}=transcribe-src\" /pathmap:\"${build_path}=transcribe-build\"")
set(CMAKE_C_FLAGS "${common}" CACHE STRING "OneSub C flags" FORCE)
set(CMAKE_CXX_FLAGS "${common} /GR /EHsc" CACHE STRING "OneSub C++ flags" FORCE)
set(CMAKE_SHARED_LINKER_FLAGS "/Brepro" CACHE STRING "OneSub reproducible DLL" FORCE)
