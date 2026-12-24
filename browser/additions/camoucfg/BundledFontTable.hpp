/*
The collection of the bundled fonts, built from a table instead of the files.

CreateCustomFontCollection opens and parses every bundled font, about 3 s of CPU
in each process of a Linux or macOS identity on Windows (#345). Given the five
properties its collection depends on, DirectWrite builds the same one without
opening a file. browser/scripts/data/windows-font-table.tsv holds them, as
browser/scripts/windows-font-table.cpp read them from DirectWrite.

Plain Win32 and C++, so that the tool compares the code the browser runs.
*/

#pragma once
#include <windows.h>
#include <dwrite_3.h>
#include <wrl/client.h>
#include <charconv>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <string>
#include <string_view>
#include <unordered_map>
#include <vector>

namespace BundledFontTable {

using Microsoft::WRL::ComPtr;

// The first line of the table: this, then the sha256 of the font bundle.
inline constexpr std::string_view kHeader = "camoufox-windows-font-table\t1\t";

struct File {
  uint64_t size;
  FILETIME time;
};

inline std::wstring Wide(std::string_view aText) {
  int length = MultiByteToWideChar(CP_UTF8, 0, aText.data(), int(aText.size()),
                                   nullptr, 0);
  std::wstring wide(length, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, aText.data(), int(aText.size()), wide.data(),
                      length);
  return wide;
}

inline std::string Utf8(std::wstring_view aText) {
  int length = WideCharToMultiByte(CP_UTF8, 0, aText.data(), int(aText.size()),
                                   nullptr, 0, nullptr, nullptr);
  std::string narrow(length, '\0');
  WideCharToMultiByte(CP_UTF8, 0, aText.data(), int(aText.size()),
                      narrow.data(), length, nullptr, nullptr);
  return narrow;
}

inline std::unordered_map<std::string, File> ListFiles(
    const std::wstring& aFontDir) {
  std::unordered_map<std::string, File> files;
  WIN32_FIND_DATAW data;
  HANDLE find = FindFirstFileW((aFontDir + L"\\*").c_str(), &data);
  if (find == INVALID_HANDLE_VALUE) {
    return files;
  }
  do {
    if (!(data.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)) {
      files[Utf8(data.cFileName)] = {
          uint64_t(data.nFileSizeHigh) << 32 | data.nFileSizeLow,
          data.ftLastWriteTime};
    }
  } while (FindNextFileW(find, &data));
  FindClose(find);
  return files;
}

inline std::vector<std::string_view> Split(std::string_view aText, char aBy) {
  std::vector<std::string_view> parts;
  for (size_t start = 0;;) {
    size_t end = aText.find(aBy, start);
    parts.push_back(aText.substr(start, end - start));
    if (end == std::string_view::npos) {
      return parts;
    }
    start = end + 1;
  }
}

template <class T>
bool Number(std::string_view aText, T& aValue) {
  auto [end, error] =
      std::from_chars(aText.data(), aText.data() + aText.size(), aValue);
  return error == std::errc() && end == aText.data() + aText.size();
}

// The collection of the fonts in aFontDir, or null with the reason in aWhyNot.
// The whole table is used or none of it: a folder that differs from it in any
// file name or size, or a DirectWrite without IDWriteFactory6 (before Windows
// 10 1709), gives null.
inline ComPtr<IDWriteFontCollection> CreateCollection(
    IDWriteFactory* aFactory, const std::wstring& aFontDir,
    const std::wstring& aTable, const char*& aWhyNot) {
  ComPtr<IDWriteFactory3> factory3;
  ComPtr<IDWriteFactory6> factory6;
  ComPtr<IDWriteFontSetBuilder> builder;
  aWhyNot = "no IDWriteFactory6";
  if (FAILED(aFactory->QueryInterface(IID_PPV_ARGS(&factory3))) ||
      FAILED(aFactory->QueryInterface(IID_PPV_ARGS(&factory6))) ||
      FAILED(factory3->CreateFontSetBuilder(&builder))) {
    return nullptr;
  }

  aWhyNot = "no table of this version";
  std::ifstream stream(aTable.c_str(), std::ios::binary | std::ios::ate);
  std::string text(stream ? size_t(stream.tellg()) : 0, '\0');
  stream.seekg(0);
  stream.read(text.data(), std::streamsize(text.size()));
  if (text.compare(0, kHeader.size(), kHeader) != 0) {
    return nullptr;
  }

  const auto files = ListFiles(aFontDir);
  size_t known = 0;
  std::vector<std::string_view> lines = Split(text, '\n');
  for (size_t i = 1; i < lines.size(); ++i) {
    const auto fields = Split(lines[i], '\t');
    if (fields[0] == "file") {
      // Not by time: unpacking a release does not keep it.
      aWhyNot = "the fonts folder differs from the table";
      uint64_t size;
      const auto file = fields.size() == 3 && Number(fields[2], size)
                            ? files.find(std::string(fields[1]))
                            : files.end();
      if (file == files.end() || file->second.size != size) {
        return nullptr;
      }
      ++known;
      continue;
    }
    if (fields[0].empty()) {
      continue;
    }

    // face, file, index in the file, axis values, weight, stretch, style,
    // family names, face names
    aWhyNot = "a face of the table was refused";
    uint32_t index;
    if (fields[0] != "face" || fields.size() != 9 ||
        !Number(fields[2], index)) {
      return nullptr;
    }
    const auto file = files.find(std::string(fields[1]));
    if (file == files.end()) {
      return nullptr;
    }
    std::vector<DWRITE_FONT_AXIS_VALUE> axes;
    for (std::string_view axis : Split(fields[3], ';')) {
      DWRITE_FONT_AXIS_VALUE value;
      if (axis.size() < 6 || axis[4] != '=' ||
          !Number(axis.substr(5), value.value)) {
        return nullptr;
      }
      memcpy(&value.axisTag, axis.data(), 4);
      axes.push_back(value);
    }

    // DirectWrite reads the strings in AddFontFaceReference, so they live
    // until then.
    struct Property {
      DWRITE_FONT_PROPERTY_ID id;
      std::wstring value;
      std::wstring locale;
    };
    std::vector<Property> values;
    values.push_back({DWRITE_FONT_PROPERTY_ID_WEIGHT, Wide(fields[4]), L""});
    values.push_back({DWRITE_FONT_PROPERTY_ID_STRETCH, Wide(fields[5]), L""});
    values.push_back({DWRITE_FONT_PROPERTY_ID_STYLE, Wide(fields[6]), L""});
    for (size_t names : {7, 8}) {
      // Two faces of LucidaGrande.ttc have no family name.
      if (fields[names].empty()) {
        continue;
      }
      for (std::string_view name : Split(fields[names], '|')) {
        const size_t equals = name.find('=');
        if (equals == std::string_view::npos) {
          return nullptr;
        }
        values.push_back(
            {names == 7
                 ? DWRITE_FONT_PROPERTY_ID_WEIGHT_STRETCH_STYLE_FAMILY_NAME
                 : DWRITE_FONT_PROPERTY_ID_WEIGHT_STRETCH_STYLE_FACE_NAME,
             Wide(name.substr(equals + 1)), Wide(name.substr(0, equals))});
      }
    }
    std::vector<DWRITE_FONT_PROPERTY> properties;
    for (const Property& p : values) {
      properties.push_back({p.id, p.value.c_str(), p.locale.c_str()});
    }

    // With the last-write time given, DirectWrite does not open the file here.
    const std::wstring path = aFontDir + L"\\" + Wide(fields[1]);
    ComPtr<IDWriteFontFile> fontFile;
    ComPtr<IDWriteFontFaceReference1> reference;
    if (FAILED(aFactory->CreateFontFileReference(
            path.c_str(), &file->second.time, &fontFile)) ||
        FAILED(factory6->CreateFontFaceReference(
            fontFile.Get(), index, DWRITE_FONT_SIMULATIONS_NONE, axes.data(),
            UINT32(axes.size()), &reference)) ||
        FAILED(builder->AddFontFaceReference(
            reference.Get(), properties.data(), UINT32(properties.size())))) {
      return nullptr;
    }
  }
  if (known != files.size()) {
    aWhyNot = "the fonts folder differs from the table";
    return nullptr;
  }

  aWhyNot = "DirectWrite refused the font set";
  ComPtr<IDWriteFontSet> set;
  ComPtr<IDWriteFontCollection1> collection;
  if (FAILED(builder->CreateFontSet(&set)) ||
      FAILED(factory3->CreateFontCollectionFromFontSet(set.Get(),
                                                       &collection))) {
    return nullptr;
  }
  return collection;
}

}  // namespace BundledFontTable
