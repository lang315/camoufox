/*
The bundled fonts' collection and names, from tables instead of the files.

CreateCustomFontCollection opens and parses every bundled font, about 3 s of CPU
in each process of a Linux or macOS identity on Windows (#345). Given the five
properties its collection depends on, DirectWrite builds the same one without
opening a file. browser/scripts/data/windows-font-table.tsv holds them, as
browser/scripts/windows-font-table.cpp read them from DirectWrite.

The first font name that is no family's own makes the parent load every font and
read its `name` table, over 4 s that the page waits for (#831).
windows-font-names.tsv holds what Firefox asks there. It is a file of its own so that
no other process reads it.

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
inline constexpr std::string_view kNamesHeader =
    "camoufox-windows-font-names\t1\t";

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

// The file's name in lower case, because DirectWrite answers with the path in
// capitals. Empty for a font that is not a local file.
inline std::string LowerLeaf(IDWriteFontFile* aFile) {
  ComPtr<IDWriteFontFileLoader> loader;
  ComPtr<IDWriteLocalFontFileLoader> local;
  const void* key;
  UINT32 size, length;
  if (FAILED(aFile->GetLoader(&loader)) || FAILED(loader.As(&local)) ||
      FAILED(aFile->GetReferenceKey(&key, &size)) ||
      FAILED(local->GetFilePathLengthFromKey(key, size, &length))) {
    return "";
  }
  std::wstring path(length + 1, L'\0');
  if (FAILED(local->GetFilePathFromKey(key, size, path.data(), length + 1))) {
    return "";
  }
  path.resize(length);
  std::string leaf = Utf8(path.substr(path.rfind(L'\\') + 1));
  for (char& c : leaf) {
    c = c >= 'A' && c <= 'Z' ? char(c + ('a' - 'A')) : c;
  }
  return leaf;
}

// The shortest text that reads back as the same values.
inline std::string AxesText(const std::vector<DWRITE_FONT_AXIS_VALUE>& aAxes) {
  std::string joined;
  for (const auto& axis : aAxes) {
    char value[32];
    joined += joined.empty() ? "" : ";";
    joined.append(reinterpret_cast<const char*>(&axis.axisTag), 4);
    joined += '=';
    joined.append(value,
                  std::to_chars(value, value + sizeof value, axis.value).ptr);
  }
  return joined;
}

// What tells one bundled face from another: its file, index and axis values,
// with tabs between. Empty for a font that is not a local file.
inline std::string FaceKey(IDWriteFontFaceReference* aReference) {
  ComPtr<IDWriteFontFaceReference1> reference;
  ComPtr<IDWriteFontFile> file;
  if (FAILED(aReference->QueryInterface(IID_PPV_ARGS(&reference))) ||
      FAILED(reference->GetFontFile(&file))) {
    return "";
  }
  std::vector<DWRITE_FONT_AXIS_VALUE> axes(reference->GetFontAxisValueCount());
  if (FAILED(reference->GetFontAxisValues(axes.data(), UINT32(axes.size())))) {
    return "";
  }
  return LowerLeaf(file.Get()) + '\t' +
         std::to_string(reference->GetFontFaceIndex()) + '\t' + AxesText(axes);
}

// What Firefox's shared font list asks DirectWrite about a face.
struct Face {
  int weight;
  int stretch;
  int style;
  std::string postScriptName;
  // The face's `name` table in base64, cut down to the records Firefox reads.
  std::string names;
};
using Faces = std::unordered_map<std::string, Face>;

// Every bundled face, by FaceKey. Empty with the reason in aWhyNot unless aNames
// is for the font bundle of aTable, whose files CreateCollection has checked.
inline Faces LoadFaces(const std::wstring& aNames, const std::wstring& aTable,
                       const char*& aWhyNot) {
  Faces faces;
  std::ifstream stream(aNames.c_str(), std::ios::binary);
  std::string line;
  aWhyNot = "no names of this version";
  if (!std::getline(stream, line) ||
      line.compare(0, kNamesHeader.size(), kNamesHeader) != 0) {
    return faces;
  }
  std::ifstream table(aTable.c_str(), std::ios::binary);
  std::string header;
  std::getline(table, header);
  aWhyNot = "the names are for another font bundle";
  if (header != std::string(kHeader) + line.substr(kNamesHeader.size())) {
    return faces;
  }
  // The faces of a variable font share a file and an index, and so a names row,
  // which comes before theirs.
  std::unordered_map<std::string, std::string> names;
  aWhyNot = "a row of the names is not whole";
  while (std::getline(stream, line)) {
    const auto fields = Split(line, '\t');
    if (fields[0] == "names" && fields.size() == 4) {
      names.emplace(std::string(fields[1]) + '\t' + std::string(fields[2]),
                    fields[3]);
      continue;
    }
    // face, file, index in the file, axis values, weight, stretch, style,
    // PostScript name
    Face face;
    if (fields[0] != "face" || fields.size() != 8 ||
        !Number(fields[4], face.weight) || !Number(fields[5], face.stretch) ||
        !Number(fields[6], face.style)) {
      return {};
    }
    const std::string file =
        std::string(fields[1]) + '\t' + std::string(fields[2]);
    const auto row = names.find(file);
    if (row == names.end()) {
      return {};
    }
    face.postScriptName = fields[7];
    face.names = row->second;
    faces.emplace(file + '\t' + std::string(fields[3]), std::move(face));
  }
  return faces;
}

// The row of a family's font, or null when aFaces has none. It comes through the
// font's reference, because GetFont loads the font: 3.3 s for the whole bundle,
// against 12 ms (#831). aSimulated says that DirectWrite makes the font from
// another face, and it has no row.
inline const Face* FindFace(const Faces& aFaces, IDWriteFontFamily* aFamily,
                            UINT32 aIndex, bool& aSimulated) {
  ComPtr<IDWriteFontList1> list;
  ComPtr<IDWriteFontFaceReference> reference;
  aSimulated = false;
  if (aFaces.empty() || FAILED(aFamily->QueryInterface(IID_PPV_ARGS(&list))) ||
      FAILED(list->GetFontFaceReference(aIndex, &reference))) {
    return nullptr;
  }
  aSimulated = reference->GetSimulations() != DWRITE_FONT_SIMULATIONS_NONE;
  const auto row =
      aSimulated ? aFaces.end() : aFaces.find(FaceKey(reference.Get()));
  return row == aFaces.end() ? nullptr : &row->second;
}

}  // namespace BundledFontTable
