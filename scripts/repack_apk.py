#!/usr/bin/env python3
"""Store native libraries uncompressed on 16 KiB boundaries in a new APK.

Android loads these libraries directly from the APK. gogio can compress
them, and zipalign skips compressed entries. Rewrite each .so as STORED
and pad its local ZIP header. Sign the resulting APK before installing it.
"""
import shutil
import struct
import sys
import zipfile

PAGE = 16 * 1024


def repack(src_path, dst_path):
    src = zipfile.ZipFile(src_path)
    stored = 0
    with zipfile.ZipFile(dst_path, "w") as out:
        for info in src.infolist():
            base = info.filename.rsplit("/", 1)[-1]
            # Repacking invalidates the old v1 signature. Drop its files
            # before the caller signs the new archive.
            if info.filename.startswith("META-INF/") and (
                base == "MANIFEST.MF"
                or base.endswith(".SF")
                or base.endswith(".RSA")
                or base.endswith(".DSA")
                or base.endswith(".EC")
            ):
                continue

            data = src.read(info.filename)
            zi = zipfile.ZipInfo(info.filename, date_time=info.date_time)
            zi.external_attr = info.external_attr
            zi.create_system = info.create_system

            if info.filename.endswith(".so"):
                zi.compress_type = zipfile.ZIP_STORED
                # Pad the local header so the first byte of library data
                # lands on a 16 KiB boundary.
                header = out.fp.tell() + 30 + len(zi.filename.encode())
                zi.extra = b"\0" * ((-header) % PAGE)
                stored += 1
            else:
                zi.compress_type = info.compress_type

            out.writestr(zi, data)

    if stored == 0:
        print("repack: no native libraries found", file=sys.stderr)
        return 1
    print(f"repack: {stored} native libs stored and {PAGE}-aligned")
    return 0


if __name__ == "__main__":
    sys.exit(repack(sys.argv[1], sys.argv[2]))
