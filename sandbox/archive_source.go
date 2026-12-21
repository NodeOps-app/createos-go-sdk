package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/NodeOps-app/createos-go-sdk/structs"
)

type preparedArchiveSource struct {
	url   string
	strip int
}
type preparedSource struct {
	git     *preparedGitSource
	archive *preparedArchiveSource
}

func prepareSource(source structs.SandboxSource, base string) (*preparedSource, error) {
	switch value := source.(type) {
	case nil:
		return nil, nil
	case structs.GitSource:
		return prepareSource(&value, base)
	case *structs.GitSource:
		if value == nil {
			return nil, errors.New("source must not be a typed nil")
		}
		git, err := prepareGitSource(value, base)
		return &preparedSource{git: git}, err
	case structs.ArchiveSource:
		return prepareSource(&value, base)
	case *structs.ArchiveSource:
		if value == nil {
			return nil, errors.New("source must not be a typed nil")
		}
		api, err := url.Parse(base)
		if err != nil || api.Scheme != "https" {
			return nil, errors.New("archive sources require HTTPS API")
		}
		parsed, err := url.Parse(value.URL)
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || strings.ContainsAny(value.URL, "#\\") || strings.ContainsFunc(value.URL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) || (value.Type != "" && value.Type != "archive") {
			return nil, errors.New("invalid archive source URL or type")
		}
		if value.StripComponents < 0 || value.StripComponents > 32 {
			return nil, errors.New("strip components must be from 0 through 32")
		}
		return &preparedSource{archive: &preparedArchiveSource{value.URL, value.StripComponents}}, nil
	default:
		return nil, errors.New("unsupported sandbox source")
	}
}

const archiveSourceScript = `import gzip
import os
import shutil
import stat
import struct
import sys
import tarfile
import tempfile
import urllib.parse
import urllib.request
import zipfile
from pathlib import Path

MAX_DOWNLOAD = 100 * 1024 * 1024
MAX_EXPANDED = 512 * 1024 * 1024
MAX_ENTRIES = 10000
MAX_METADATA = 1024 * 1024
CHUNK = 64 * 1024
DESTINATION = Path('/workspace/repo')


def validate_url(value):
    parsed = urllib.parse.urlsplit(value)
    if (parsed.scheme != 'https' or not parsed.hostname or '@' in parsed.netloc
            or parsed.username is not None or parsed.password is not None
            or '\\' in value or '#' in value
            or any(ord(char) <= 32 or ord(char) == 127 for char in value)):
        raise ValueError('Invalid archive URL')
    return value


class HttpsRedirects(urllib.request.HTTPRedirectHandler):
    def __init__(self):
        self.count = 0

    def redirect_request(self, request, response, code, message, headers, new_url):
        self.count += 1
        if self.count > 5:
            raise ValueError('Archive redirect limit exceeded')
        validate_url(new_url)
        return super().redirect_request(request, response, code, message, headers, new_url)


class GuardedTar:
    def __init__(self, file):
        self.file = file

    def __getattr__(self, name):
        return getattr(self.file, name)

    def read(self, size=-1):
        if size < 0 or size > MAX_METADATA:
            raise ValueError('Archive metadata exceeds limit')
        return self.file.read(size)


class Extractor:
    def __init__(self, directory, strip):
        self.directory = directory
        self.strip = strip
        self.entries = 0
        self.nodes = set()
        self.directories = set()
        self.expanded = 0

    def path(self, name, directory):
        self.entries += 1
        if self.entries > MAX_ENTRIES or len(name) > 4096:
            raise ValueError('Archive entry limit exceeded')
        if '\x00' in name or '\\' in name or name.startswith('/'):
            raise ValueError('Invalid archive path')
        parts = name.split('/')
        if '..' in parts:
            raise ValueError('Invalid archive path')
        parts = [part for part in parts if part not in ('', '.')]
        if not parts and not directory:
            raise ValueError('Invalid archive file')
        if len(parts) <= self.strip:
            return None
        return Path(*parts[self.strip:])

    def reserve(self, path):
        if len(self.nodes) >= MAX_ENTRIES:
            raise ValueError('Archive filesystem entry limit exceeded')
        self.nodes.add(path)

    def mkdir(self, relative):
        current = Path()
        for part in relative.parts:
            current = current / part
            if current in self.nodes:
                if current not in self.directories:
                    raise ValueError('Archive file/directory collision')
            else:
                self.reserve(current)
                (self.directory / current).mkdir(mode=0o755)
                self.directories.add(current)

    def write(self, name, size, mode, stream):
        relative = self.path(name, False)
        if relative is None:
            return
        if size < 0 or size > MAX_EXPANDED - self.expanded:
            raise ValueError('Archive expanded size limit exceeded')
        self.mkdir(relative.parent)
        if relative in self.nodes:
            raise ValueError('Duplicate archive file')
        self.reserve(relative)
        target = self.directory / relative
        written = 0
        with target.open('xb') as output:
            while True:
                chunk = stream.read(CHUNK)
                if not chunk:
                    break
                written += len(chunk)
                self.expanded += len(chunk)
                if self.expanded > MAX_EXPANDED or written > size:
                    raise ValueError('Archive expanded size limit exceeded')
                output.write(chunk)
        if written != size:
            raise ValueError('Incomplete archive entry')
        target.chmod(0o755 if mode & 0o111 else 0o644)

    def directory_entry(self, name):
        relative = self.path(name, True)
        if relative is not None:
            self.mkdir(relative)


def check_zip_directory(path):
    size = path.stat().st_size
    with path.open('rb') as file:
        start = max(0, size - 65557)
        file.seek(start)
        tail = file.read(65557)
        index = tail.rfind(b'PK\x05\x06')
        if index < 0 or len(tail) - index < 22:
            raise ValueError('Invalid ZIP directory')
        fields = struct.unpack('<4s4H2IH', tail[index:index + 22])
        _, disk, central_disk, disk_entries, entries, central_size, offset, comment = fields
        if (disk or central_disk or disk_entries != entries or entries > MAX_ENTRIES
                or central_size > 16 * MAX_METADATA or offset + central_size != start + index
                or index + 22 + comment != len(tail)):
            raise ValueError('ZIP directory exceeds supported limits')
        file.seek(offset)
        central = file.read(central_size)
    position = 0
    count = 0
    while position < len(central):
        if central[position:position + 4] != b'PK\x01\x02' or len(central) - position < 46:
            raise ValueError('Invalid ZIP entry')
        name, extra, comment = struct.unpack_from('<3H', central, position + 28)
        position += 46 + name + extra + comment
        count += 1
        if count > MAX_ENTRIES or position > len(central):
            raise ValueError('ZIP entry limit exceeded')
    if count != entries:
        raise ValueError('Invalid ZIP entry count')


def extract_archive(download, scratch, staging, strip):
    extractor = Extractor(staging, strip)
    if zipfile.is_zipfile(download):
        check_zip_directory(download)
        with zipfile.ZipFile(download) as archive:
            for entry in archive.infolist():
                mode = entry.external_attr >> 16
                kind = stat.S_IFMT(mode)
                if kind not in (0, stat.S_IFREG, stat.S_IFDIR) or entry.flag_bits & 1:
                    raise ValueError('Unsupported ZIP entry')
                if entry.is_dir():
                    extractor.directory_entry(entry.orig_filename)
                else:
                    with archive.open(entry) as stream:
                        extractor.write(entry.orig_filename, entry.file_size, mode, stream)
        return
    raw = download
    with download.open('rb') as file:
        compressed = file.read(2) == b'\x1f\x8b'
    if compressed:
        raw = scratch / 'expanded.tar'
        total = 0
        with gzip.open(download, 'rb') as stream, raw.open('xb') as output:
            while True:
                chunk = stream.read(CHUNK)
                if not chunk:
                    break
                total += len(chunk)
                if total > MAX_EXPANDED:
                    raise ValueError('Expanded archive limit exceeded')
                output.write(chunk)
    with raw.open('rb') as file, tarfile.open(fileobj=GuardedTar(file), mode='r:') as archive:
        for entry in archive:
            if entry.isdir():
                extractor.directory_entry(entry.name)
            elif entry.type in (tarfile.REGTYPE, tarfile.AREGTYPE) and entry.sparse is None:
                with archive.extractfile(entry) as stream:
                    extractor.write(entry.name, entry.size, entry.mode, stream)
            else:
                raise ValueError('Unsupported TAR entry')


def main():
    url = validate_url(sys.stdin.readline().rstrip('\n'))
    strip = int(sys.argv[1])
    if not 0 <= strip <= 32 or DESTINATION.exists() or DESTINATION.is_symlink():
        raise ValueError('Invalid archive destination or strip count')
    DESTINATION.parent.mkdir(parents=True, exist_ok=True)
    staging = Path(tempfile.mkdtemp(prefix='.createos-source-', dir=DESTINATION.parent))
    try:
        with tempfile.TemporaryDirectory(prefix='createos-download-') as temporary:
            scratch = Path(temporary)
            download = scratch / 'download'
            opener = urllib.request.build_opener(HttpsRedirects())
            request = urllib.request.Request(url, headers={'User-Agent': 'CreateOS-Sandbox-Source'})
            total = 0
            with opener.open(request, timeout=30) as response, download.open('xb') as output:
                while True:
                    chunk = response.read(CHUNK)
                    if not chunk:
                        break
                    total += len(chunk)
                    if total > MAX_DOWNLOAD:
                        raise ValueError('Archive download limit exceeded')
                    output.write(chunk)
            extract_archive(download, scratch, staging, strip)
        os.replace(staging, DESTINATION)
    finally:
        if staging.exists():
            shutil.rmtree(staging)


try:
    main()
except Exception:
    print('Archive source initialization failed', file=sys.stderr)
    sys.exit(1)
`

func initializeSource(ctx context.Context, instance *Instance, source *preparedSource, options structs.RequestOptions) error {
	if source.git != nil {
		return initializeGitSource(ctx, instance, source.git, options)
	}
	options.DisableRetry = true
	if options.Timeout <= 0 {
		options.Timeout = 180 * time.Second
	}
	result, err := instance.RunCommand(ctx, structs.RunCommandRequest{Command: "python3", Arguments: []string{"-c", archiveSourceScript, strconv.Itoa(source.archive.strip)}, StandardInput: source.archive.url + "\n"}, structs.ExecOptions{RequestOptions: options})
	if err == nil && result.Result.ExitCode == 0 && result.Result.ErrorMessage == "" {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	status := "sandbox destruction requested"
	if err := instance.Destroy(cleanup); err != nil {
		status = "cleanup failed, destroy it manually"
	}
	return fmt.Errorf("archive source initialization failed for sandbox %q; %s", instance.ID(), status)
}
