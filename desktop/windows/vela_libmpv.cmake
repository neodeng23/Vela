# Vela: bundle the full libmpv build instead of the trimmed one shipped by
# media_kit_libs_windows_video (which lacks libavcodec's bitmap subtitle
# decoders for PGS and the truehd decoder). See LIBMPV.md.
#
# The archive is downloaded, verified and extracted during CMake configure
# only when build/windows/x64/libmpv-full/libmpv-2.dll is missing or is not
# the expected build. flutter clean removes the build directory, so the next
# build downloads it again.

set(VELA_LIBMPV_URL "https://github.com/shinchiro/mpv-winbuild-cmake/releases/download/20261108/mpv-dev-x86_64-20261108-git-55d3feb45c.7z")
set(VELA_LIBMPV_ARCHIVE_SHA256 "7c147cb7ceaba717414e782ef4398de728f679db6e86daaa8aeb175670cb7994")
set(VELA_LIBMPV_DLL_SHA256 "cd99c0f06abd0090a4d216f24755aefa2d7cc594b623959dce961dc52333cd46")
set(VELA_LIBMPV_DLL_SIZE "121627648")
set(VELA_LIBMPV_CACHE_DIR "${CMAKE_BINARY_DIR}/libmpv-full")
set(VELA_LIBMPV_ARCHIVE "${VELA_LIBMPV_CACHE_DIR}/mpv-dev-x86_64-20261108-git-55d3feb45c.7z")
set(VELA_LIBMPV_DLL "${VELA_LIBMPV_CACHE_DIR}/libmpv-2.dll")

set(VELA_LIBMPV_DLL_OK FALSE)
if(EXISTS "${VELA_LIBMPV_DLL}")
  file(SHA256 "${VELA_LIBMPV_DLL}" VELA_LIBMPV_CURRENT_SHA256)
  if(VELA_LIBMPV_CURRENT_SHA256 STREQUAL VELA_LIBMPV_DLL_SHA256)
    set(VELA_LIBMPV_DLL_OK TRUE)
  endif()
endif()

if(NOT VELA_LIBMPV_DLL_OK)
  message(STATUS "Vela: ensuring full libmpv-2.dll in ${VELA_LIBMPV_CACHE_DIR}")
  file(MAKE_DIRECTORY "${VELA_LIBMPV_CACHE_DIR}")

  set(VELA_LIBMPV_ARCHIVE_OK FALSE)
  if(EXISTS "${VELA_LIBMPV_ARCHIVE}")
    file(SHA256 "${VELA_LIBMPV_ARCHIVE}" VELA_LIBMPV_CURRENT_ARCHIVE_SHA256)
    if(VELA_LIBMPV_CURRENT_ARCHIVE_SHA256 STREQUAL VELA_LIBMPV_ARCHIVE_SHA256)
      set(VELA_LIBMPV_ARCHIVE_OK TRUE)
    endif()
  endif()

  if(NOT VELA_LIBMPV_ARCHIVE_OK)
    file(REMOVE "${VELA_LIBMPV_ARCHIVE}")
    message(STATUS "Vela: downloading full libmpv from ${VELA_LIBMPV_URL}")
    file(DOWNLOAD "${VELA_LIBMPV_URL}" "${VELA_LIBMPV_ARCHIVE}"
      EXPECTED_HASH "SHA256=${VELA_LIBMPV_ARCHIVE_SHA256}"
      TLS_VERIFY ON
      TIMEOUT 300
      STATUS VELA_LIBMPV_DOWNLOAD_STATUS)
    list(GET VELA_LIBMPV_DOWNLOAD_STATUS 0 VELA_LIBMPV_DOWNLOAD_CODE)
    list(GET VELA_LIBMPV_DOWNLOAD_STATUS 1 VELA_LIBMPV_DOWNLOAD_MESSAGE)
    if(NOT VELA_LIBMPV_DOWNLOAD_CODE EQUAL 0)
      file(REMOVE "${VELA_LIBMPV_ARCHIVE}")
      message(FATAL_ERROR
        "Vela: failed to download the full libmpv archive from ${VELA_LIBMPV_URL}: ${VELA_LIBMPV_DOWNLOAD_MESSAGE}. "
        "Check network access to GitHub, or place the archive/libmpv-2.dll in ${VELA_LIBMPV_CACHE_DIR} as described in desktop/windows/LIBMPV.md.")
    endif()
  endif()

  set(VELA_LIBMPV_EXTRACT_DIR "${VELA_LIBMPV_CACHE_DIR}/extract")
  file(REMOVE_RECURSE "${VELA_LIBMPV_EXTRACT_DIR}")
  file(MAKE_DIRECTORY "${VELA_LIBMPV_EXTRACT_DIR}")
  execute_process(
    COMMAND "${CMAKE_COMMAND}" -E tar xzf "${VELA_LIBMPV_ARCHIVE}"
    WORKING_DIRECTORY "${VELA_LIBMPV_EXTRACT_DIR}"
    RESULT_VARIABLE VELA_LIBMPV_EXTRACT_RESULT
    OUTPUT_QUIET
    ERROR_VARIABLE VELA_LIBMPV_EXTRACT_ERROR)
  if(NOT VELA_LIBMPV_EXTRACT_RESULT EQUAL 0 OR NOT EXISTS "${VELA_LIBMPV_EXTRACT_DIR}/libmpv-2.dll")
    file(REMOVE_RECURSE "${VELA_LIBMPV_EXTRACT_DIR}")
    message(FATAL_ERROR "Vela: failed to extract libmpv-2.dll from ${VELA_LIBMPV_ARCHIVE}: ${VELA_LIBMPV_EXTRACT_ERROR}")
  endif()

  file(SHA256 "${VELA_LIBMPV_EXTRACT_DIR}/libmpv-2.dll" VELA_LIBMPV_EXTRACTED_SHA256)
  if(NOT VELA_LIBMPV_EXTRACTED_SHA256 STREQUAL VELA_LIBMPV_DLL_SHA256)
    file(REMOVE_RECURSE "${VELA_LIBMPV_EXTRACT_DIR}")
    message(FATAL_ERROR "Vela: extracted libmpv-2.dll SHA-256 ${VELA_LIBMPV_EXTRACTED_SHA256} does not match expected ${VELA_LIBMPV_DLL_SHA256}. See desktop/windows/LIBMPV.md.")
  endif()

  file(REMOVE "${VELA_LIBMPV_DLL}")
  file(COPY "${VELA_LIBMPV_EXTRACT_DIR}/libmpv-2.dll" DESTINATION "${VELA_LIBMPV_CACHE_DIR}")
  file(REMOVE_RECURSE "${VELA_LIBMPV_EXTRACT_DIR}")

  file(SHA256 "${VELA_LIBMPV_DLL}" VELA_LIBMPV_CURRENT_SHA256)
  if(NOT VELA_LIBMPV_CURRENT_SHA256 STREQUAL VELA_LIBMPV_DLL_SHA256)
    message(FATAL_ERROR "Vela: libmpv-2.dll in ${VELA_LIBMPV_CACHE_DIR} has unexpected SHA-256 ${VELA_LIBMPV_CURRENT_SHA256}. See desktop/windows/LIBMPV.md.")
  endif()
endif()

# Replace the trimmed DLL from media_kit_libs_windows_video with the verified
# full build. The application's install step copies PLUGIN_BUNDLED_LIBRARIES
# into the runner directory, so the bundled libmpv-2.dll is always the full one.
list(REMOVE_ITEM PLUGIN_BUNDLED_LIBRARIES "${CMAKE_BINARY_DIR}/libmpv/libmpv-2.dll")
list(APPEND PLUGIN_BUNDLED_LIBRARIES "${VELA_LIBMPV_DLL}")
