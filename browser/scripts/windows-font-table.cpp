// Write or check browser/scripts/data/windows-font-table.tsv and
// windows-font-names.tsv, on Windows (#345, #831).
//
//   cl /EHsc /O2 /std:c++17 /utf-8 windows-font-table.cpp dwrite.lib
//   windows-font-table write FONTS TABLE NAMES BUNDLE_SHA256
//   windows-font-table check FONTS TABLE NAMES
//
// FONTS is the fonts folder of a Windows package. `write` reads the table from
// the collection DirectWrite makes from the files. `check` builds that collection
// and the table's, with the code the browser runs, and compares every family and
// face by position, and each face's rows in the names with its font, found as the
// browser finds them.
#define NOMINMAX
#include "../additions/camoucfg/BundledFontTable.hpp"
#include <wincrypt.h>
#include <algorithm>
#include <atomic>
#include <cstdio>
#include <map>
#include <set>
#include <utility>
#pragma comment(lib, "crypt32")

using namespace BundledFontTable;
using Names = std::vector<std::pair<std::string, std::string>>;  // locale, value

#define CHECK(x)                                                     \
  do {                                                               \
    HRESULT result_ = (x);                                           \
    if (FAILED(result_)) {                                           \
      fprintf(stderr, "line %d: %08lx %s\n", __LINE__, result_, #x); \
      exit(2);                                                       \
    }                                                                \
  } while (0)

template <class T>
class Counted : public T {
 public:
  HRESULT STDMETHODCALLTYPE QueryInterface(REFIID aId, void** aOut) override {
    if (aId != __uuidof(IUnknown) && aId != __uuidof(T)) {
      *aOut = nullptr;
      return E_NOINTERFACE;
    }
    *aOut = this;
    AddRef();
    return S_OK;
  }
  ULONG STDMETHODCALLTYPE AddRef() override { return ++mCount; }
  ULONG STDMETHODCALLTYPE Release() override {
    ULONG count = --mCount;
    if (!count) delete this;
    return count;
  }
  virtual ~Counted() = default;

 private:
  std::atomic<ULONG> mCount{1};
};

// The files in the order Firefox's own enumerator gives them, which is the order
// FindNextFile does: DirectWrite breaks ties between faces by it.
class Enumerator final : public Counted<IDWriteFontFileEnumerator> {
 public:
  Enumerator(IDWriteFactory* aFactory, const std::wstring& aDir)
      : mFactory(aFactory), mDir(aDir) {
    WIN32_FIND_DATAW data;
    HANDLE find = FindFirstFileW((aDir + L"\\*").c_str(), &data);
    if (find == INVALID_HANDLE_VALUE) return;
    do {
      if (!(data.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)) mFiles.push_back(data.cFileName);
    } while (FindNextFileW(find, &data));
    FindClose(find);
  }
  HRESULT STDMETHODCALLTYPE MoveNext(BOOL* aHas) override {
    *aHas = ++mAt < int(mFiles.size());
    return S_OK;
  }
  HRESULT STDMETHODCALLTYPE GetCurrentFontFile(IDWriteFontFile** aFile) override {
    return mFactory->CreateFontFileReference((mDir + L"\\" + mFiles[mAt]).c_str(), nullptr, aFile);
  }

 private:
  IDWriteFactory* mFactory;
  std::wstring mDir;
  std::vector<std::wstring> mFiles;
  int mAt = -1;
};

class Loader final : public Counted<IDWriteFontCollectionLoader> {
 public:
  HRESULT STDMETHODCALLTYPE CreateEnumeratorFromKey(IDWriteFactory* aFactory, const void* aKey, UINT32,
                                                    IDWriteFontFileEnumerator** aOut) override {
    *aOut = new Enumerator(aFactory, **static_cast<const std::wstring* const*>(aKey));
    return S_OK;
  }
};

static ComPtr<IDWriteFontCollection> FromFiles(IDWriteFactory* aFactory, const std::wstring& aDir) {
  ComPtr<Loader> loader;
  loader.Attach(new Loader);
  ComPtr<IDWriteFontCollection> collection;
  const std::wstring* key = &aDir;
  CHECK(aFactory->RegisterFontCollectionLoader(loader.Get()));
  CHECK(aFactory->CreateCustomFontCollection(loader.Get(), &key, sizeof key, &collection));
  aFactory->UnregisterFontCollectionLoader(loader.Get());
  return collection;
}

static Names Read(IDWriteLocalizedStrings* aStrings) {
  Names names;
  for (UINT32 i = 0; i < aStrings->GetCount(); i++) {
    UINT32 length, localeLength;
    CHECK(aStrings->GetStringLength(i, &length));
    CHECK(aStrings->GetLocaleNameLength(i, &localeLength));
    std::wstring value(length + 1, 0), locale(localeLength + 1, 0);
    CHECK(aStrings->GetString(i, value.data(), length + 1));
    CHECK(aStrings->GetLocaleName(i, locale.data(), localeLength + 1));
    value.resize(length);
    locale.resize(localeLength);
    names.emplace_back(Utf8(locale), Utf8(value));
  }
  return names;
}

static std::string Join(const Names& aNames) {
  std::string joined;
  for (auto& [locale, value] : aNames) {
    if (value.find_first_of("\t\r\n|") != std::string::npos || locale.find('=') != std::string::npos) {
      fprintf(stderr, "a name the table cannot hold: %s=%s\n", locale.c_str(), value.c_str());
      exit(2);
    }
    joined += (joined.empty() ? "" : "|") + locale + "=" + value;
  }
  return joined;
}

static std::string Lower(std::string aText) {
  for (char& c : aText) c = char(tolower(static_cast<unsigned char>(c)));
  return aText;
}

static uint16_t U16(const std::string& aData, size_t aAt) {
  return uint16_t(uint8_t(aData.at(aAt)) << 8 | uint8_t(aData.at(aAt + 1)));
}

static std::string Key(IDWriteFont* aFont) {
  ComPtr<IDWriteFont3> font3;
  ComPtr<IDWriteFontFaceReference> reference;
  CHECK(aFont->QueryInterface(IID_PPV_ARGS(&font3)));
  CHECK(font3->GetFontFaceReference(&reference));
  return FaceKey(reference.Get());
}

// The face's `name` table with only the records that ReadFaceNamesForFamily
// (gfxDWriteFontList.cpp) reads, in their order: family names (1 and 16) of every
// platform, and full and PostScript names (4 and 6) of Microsoft's. The strings
// stay as they are, so that Firefox decodes them and not this tool.
static std::string FaceNames(IDWriteFont* aFont) {
  ComPtr<IDWriteFontFace> face;
  const void* data;
  void* context;
  UINT32 size;
  BOOL exists = FALSE;
  CHECK(aFont->CreateFontFace(&face));
  CHECK(face->TryGetFontTable(DWRITE_MAKE_OPENTYPE_TAG('n', 'a', 'm', 'e'), &data, &size, &context, &exists));
  if (!exists) {
    fprintf(stderr, "a face without a name table: %s\n", Key(aFont).c_str());
    exit(2);
  }
  const std::string table(static_cast<const char*>(data), size);
  face->ReleaseFontTable(context);

  std::string records, strings;
  std::map<std::string, size_t> offsets;
  auto put = [&](size_t aValue) {
    if (aValue > 0xFFFF) {
      fprintf(stderr, "names too long: %s\n", Key(aFont).c_str());
      exit(2);
    }
    records += {char(aValue >> 8), char(aValue)};
  };
  for (size_t at = 6, end = 6 + 12 * size_t(U16(table, 2)); at < end; at += 12) {
    const uint16_t platform = U16(table, at), id = U16(table, at + 6), length = U16(table, at + 8);
    const size_t start = size_t(U16(table, 4)) + U16(table, at + 10);
    // Firefox drops the face's names at the first such record, so a table without it would differ.
    if (start + length > table.size()) {
      fprintf(stderr, "a name outside its table: %s\n", Key(aFont).c_str());
      exit(2);
    }
    if (id != 1 && id != 16 && !(platform == 3 && (id == 4 || id == 6))) continue;
    const std::string value = table.substr(start, length);
    const auto [offset, added] = offsets.emplace(value, strings.size());
    if (added) strings += value;
    records += table.substr(at, 10);
    put(offset->second);
  }
  const std::string kept = std::move(records);
  records.clear();
  put(0);
  put(kept.size() / 12);
  put(6 + kept.size());
  return records + kept + strings;
}

static std::string Base64(const std::string& aData) {
  const DWORD flags = CRYPT_STRING_BASE64 | CRYPT_STRING_NOCRLF;
  const BYTE* data = reinterpret_cast<const BYTE*>(aData.data());
  DWORD length = 0;
  CryptBinaryToStringA(data, DWORD(aData.size()), flags, nullptr, &length);
  std::string text(length, 0);
  if (!CryptBinaryToStringA(data, DWORD(aData.size()), flags, text.data(), &length)) {
    fprintf(stderr, "base64: %lu\n", GetLastError());
    exit(2);
  }
  text.resize(length);
  return text;
}

static std::string PostScriptName(IDWriteFont* aFont) {
  BOOL exists = FALSE, english = FALSE;
  UINT32 at = 0;
  ComPtr<IDWriteLocalizedStrings> strings;
  CHECK(aFont->GetInformationalStrings(DWRITE_INFORMATIONAL_STRING_POSTSCRIPT_NAME, &strings, &exists));
  if (!exists) {
    fprintf(stderr, "a face without a PostScript name\n");
    exit(2);
  }
  // As GetEnglishOrFirstName (gfxDWriteFontList.cpp) picks it.
  CHECK(strings->FindLocaleName(L"en-us", &at, &english));
  const Names names = Read(strings.Get());
  Join(names);  // refuses a name the table cannot hold
  return names.at(english ? at : 0).second;
}

// What the face's rows must say, read from its font.
static Face FaceOf(IDWriteFont* aFont) {
  return {aFont->GetWeight(), aFont->GetStretch(), aFont->GetStyle(), PostScriptName(aFont), Base64(FaceNames(aFont))};
}

static std::string Text(const Face& aFace) {
  return std::to_string(aFace.weight) + "\t" + std::to_string(aFace.stretch) + "\t" + std::to_string(aFace.style) + "\t" +
         aFace.postScriptName;
}

static std::string FaceRows(IDWriteFontCollection* aCollection, size_t& aFaces) {
  std::map<std::string, std::string> names, faces;
  for (UINT32 i = 0; i < aCollection->GetFontFamilyCount(); i++) {
    ComPtr<IDWriteFontFamily> family;
    CHECK(aCollection->GetFontFamily(i, &family));
    for (UINT32 j = 0; j < family->GetFontCount(); j++) {
      ComPtr<IDWriteFont> font;
      CHECK(family->GetFont(j, &font));
      if (font->GetSimulations() != DWRITE_FONT_SIMULATIONS_NONE) continue;
      const Face face = FaceOf(font.Get());
      const std::string key = Key(font.Get());
      names[key.substr(0, key.rfind('\t'))] = face.names;
      faces[key] = Text(face);
    }
  }
  std::string rows;
  for (auto& [file, value] : names) rows += "names\t" + file + "\t" + value + "\n";
  for (auto& [key, value] : faces) rows += "face\t" + key + "\t" + value + "\n";
  aFaces = faces.size();
  return rows;
}

static int Write(IDWriteFactory* aFactory, const std::wstring& aDir, const wchar_t* aTable, const wchar_t* aNames,
                 const std::string& aBundle) {
  const auto listed = ListFiles(aDir);
  const std::map<std::string, File> files(listed.begin(), listed.end());
  std::map<std::string, std::string> byLower;
  std::string out = std::string(kHeader) + aBundle + "\n";
  for (auto& [name, file] : files) {
    byLower[Lower(name)] = name;
    out += "file\t" + name + "\t" + std::to_string(file.size) + "\n";
  }
  ComPtr<IDWriteFontCollection1> collection;
  CHECK(FromFiles(aFactory, aDir).As(&collection));
  ComPtr<IDWriteFontSet> set;
  CHECK(collection->GetFontSet(&set));
  const UINT32 count = set->GetFontCount();
  for (UINT32 i = 0; i < count; i++) {
    ComPtr<IDWriteFontFaceReference> reference;
    ComPtr<IDWriteFontFaceReference1> reference1;
    ComPtr<IDWriteFontFile> file;
    CHECK(set->GetFontFaceReference(i, &reference));
    CHECK(reference.As(&reference1));
    CHECK(reference->GetFontFile(&file));
    if (reference->GetSimulations() != DWRITE_FONT_SIMULATIONS_NONE) {
      fprintf(stderr, "face %u is simulated\n", i);
      return 2;
    }
    std::vector<DWRITE_FONT_AXIS_VALUE> axes(reference1->GetFontAxisValueCount());
    CHECK(reference1->GetFontAxisValues(axes.data(), UINT32(axes.size())));
    auto property = [&](DWRITE_FONT_PROPERTY_ID aId) {
      BOOL exists = FALSE;
      ComPtr<IDWriteLocalizedStrings> strings;
      CHECK(set->GetPropertyValues(i, aId, &exists, &strings));
      return exists ? Read(strings.Get()) : Names();
    };
    out += "face\t" + byLower.at(LowerLeaf(file.Get())) + "\t" + std::to_string(reference->GetFontFaceIndex()) + "\t" + AxesText(axes);
    for (auto id : {DWRITE_FONT_PROPERTY_ID_WEIGHT, DWRITE_FONT_PROPERTY_ID_STRETCH, DWRITE_FONT_PROPERTY_ID_STYLE})
      out += "\t" + property(id).at(0).second;
    for (auto id : {DWRITE_FONT_PROPERTY_ID_WEIGHT_STRETCH_STYLE_FAMILY_NAME, DWRITE_FONT_PROPERTY_ID_WEIGHT_STRETCH_STYLE_FACE_NAME})
      out += "\t" + Join(property(id));
    out += "\n";
  }
  std::ofstream(aTable, std::ios::binary) << out;
  size_t faces = 0;
  const std::string names = std::string(kNamesHeader) + aBundle + "\n" + FaceRows(collection.Get(), faces);
  std::ofstream(aNames, std::ios::binary) << names;
  printf("%zu files, %u faces, %zu bytes, names of %zu faces, %zu bytes\n", files.size(), count, out.size(), faces, names.size());
  return files.empty() || !count;
}

using Fields = std::map<std::string, std::string>;

static Fields Describe(IDWriteFontFamily* aFamily) {
  ComPtr<IDWriteLocalizedStrings> names;
  CHECK(aFamily->GetFamilyNames(&names));
  return {{"names", Join(Read(names.Get()))}, {"faces", std::to_string(aFamily->GetFontCount())}};
}

static Fields Describe(IDWriteFont* aFont) {
  Fields f{{"weight", std::to_string(aFont->GetWeight())},
           {"stretch", std::to_string(aFont->GetStretch())},
           {"style", std::to_string(aFont->GetStyle())},
           {"simulations", std::to_string(aFont->GetSimulations())}};
  ComPtr<IDWriteLocalizedStrings> names;
  CHECK(aFont->GetFaceNames(&names));
  f["names"] = Join(Read(names.Get()));
  for (auto& [name, id] : {std::pair{"PostScript name", DWRITE_INFORMATIONAL_STRING_POSTSCRIPT_NAME},
                           std::pair{"full name", DWRITE_INFORMATIONAL_STRING_FULL_NAME}}) {
    BOOL exists = FALSE;
    ComPtr<IDWriteLocalizedStrings> strings;
    CHECK(aFont->GetInformationalStrings(id, &strings, &exists));
    f[name] = exists ? Join(Read(strings.Get())) : "none";
  }
  ComPtr<IDWriteFontFace> face;
  ComPtr<IDWriteFontFace5> face5;
  CHECK(aFont->CreateFontFace(&face));
  CHECK(face.As(&face5));
  UINT32 one = 1;
  ComPtr<IDWriteFontFile> file;
  CHECK(face->GetFiles(&one, &file));
  std::vector<DWRITE_FONT_AXIS_VALUE> axes(face5->GetFontAxisValueCount());
  CHECK(face5->GetFontAxisValues(axes.data(), UINT32(axes.size())));
  f["face"] = LowerLeaf(file.Get()) + " " + std::to_string(face->GetIndex()) + " " + AxesText(axes);
  DWRITE_FONT_METRICS m;
  face->GetMetrics(&m);
  f["metrics"] = std::to_string(m.designUnitsPerEm) + " " + std::to_string(m.ascent) + " " + std::to_string(m.descent) + " " +
                 std::to_string(m.lineGap) + " " + std::to_string(m.xHeight) + " " + std::to_string(face->GetGlyphCount());
  return f;
}

static int Check(IDWriteFactory* aFactory, const std::wstring& aDir, const wchar_t* aTable, const wchar_t* aNames) {
  const char* whyNot;
  auto table = CreateCollection(aFactory, aDir, aTable, whyNot);
  if (!table) {
    printf("FAIL: the table is not used: %s\n", whyNot);
    return 1;
  }
  const auto listed = LoadFaces(aNames, aTable, whyNot);
  if (listed.empty()) {
    printf("FAIL: the names are not used: %s\n", whyNot);
    return 1;
  }
  auto files = FromFiles(aFactory, aDir);
  UINT32 families = files->GetFontFamilyCount(), fonts = 0, differences = 0;
  std::set<std::string> keys;
  auto compare = [&](const std::string& aWhere, const Fields& aFiles, const Fields& aTableFields) {
    for (auto& [name, value] : aFiles) {
      if (value != aTableFields.at(name) && ++differences <= 40)
        printf("DIFFERENT %s %s: files [%s] table [%s]\n", aWhere.c_str(), name.c_str(), value.c_str(), aTableFields.at(name).c_str());
    }
  };
  compare("collection", {{"families", std::to_string(families)}}, {{"families", std::to_string(table->GetFontFamilyCount())}});
  for (UINT32 i = 0; i < std::min(families, table->GetFontFamilyCount()); i++) {
    ComPtr<IDWriteFontFamily> a, b;
    CHECK(files->GetFontFamily(i, &a));
    CHECK(table->GetFontFamily(i, &b));
    compare("family " + std::to_string(i), Describe(a.Get()), Describe(b.Get()));
    for (UINT32 j = 0; j < std::min(a->GetFontCount(), b->GetFontCount()); j++, fonts++) {
      ComPtr<IDWriteFont> x, y;
      CHECK(a->GetFont(j, &x));
      CHECK(b->GetFont(j, &y));
      const std::string where = "font " + std::to_string(i) + "/" + std::to_string(j);
      compare(where, Describe(x.Get()), Describe(y.Get()));
      bool simulated;
      const Face* row = FindFace(listed, b.Get(), j, simulated);
      const bool real = x->GetSimulations() == DWRITE_FONT_SIMULATIONS_NONE;
      const Face face = real ? FaceOf(x.Get()) : Face();
      compare(where, {{"is simulated", real ? "no" : "yes"}, {"row", real ? Text(face) : "none"}, {"name records", face.names}},
              {{"is simulated", simulated ? "yes" : "no"}, {"row", row ? Text(*row) : "none"}, {"name records", row ? row->names : ""}});
      if (real) keys.insert(Key(x.Get()));
    }
  }
  compare("names", {{"faces", std::to_string(keys.size())}}, {{"faces", std::to_string(listed.size())}});
  printf("%s: %u families, %u fonts and the names of %zu faces compared, %u differences\n", differences || !fonts ? "FAIL" : "PASS", families,
         fonts, keys.size(), differences);
  return differences || !fonts;
}

int wmain(int aCount, wchar_t** aArgs) {
  SetConsoleOutputCP(CP_UTF8);
  ComPtr<IDWriteFactory> factory;
  CHECK(DWriteCreateFactory(DWRITE_FACTORY_TYPE_SHARED, __uuidof(IDWriteFactory),
                            reinterpret_cast<IUnknown**>(factory.GetAddressOf())));
  const std::wstring mode = aCount > 1 ? aArgs[1] : L"";
  if (mode == L"write" && aCount == 6) return Write(factory.Get(), aArgs[2], aArgs[3], aArgs[4], Utf8(aArgs[5]));
  if (mode == L"check" && aCount == 5) return Check(factory.Get(), aArgs[2], aArgs[3], aArgs[4]);
  fprintf(stderr, "usage: windows-font-table write FONTS TABLE NAMES BUNDLE_SHA256 | check FONTS TABLE NAMES\n");
  return 2;
}
