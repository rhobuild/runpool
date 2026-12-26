// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/opencontainers/go-digest"
	spec "github.com/opencontainers/image-spec/specs-go/v1"
)

// Image is what one platform of an index runs.
type Image struct {
	Digest, User        string
	Labels              map[string]string
	Entrypoint, Command []string
	Rest                spec.ImageConfig // what else the settings say: variables, folder, volumes, ports

	layers []blob          // the first one is at the bottom
	plain  []digest.Digest // of the tar of each layer, as the settings name it
}

// Image gives the one for Linux on an architecture, in Go's words. Its settings
// have to say the same architecture, and to name as many layers as it has.
func (l *Layout) Image(architecture string) (*Image, error) {
	var found []digest.Digest
	for _, d := range l.index.Manifests {
		if d.Platform != nil && d.Platform.OS == "linux" && d.Platform.Architecture == architecture {
			found = append(found, d.Digest)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("the index has %d images for linux/%s, and not one", len(found), architecture)
	}
	one := l.images[found[0]]
	var s spec.Image
	if err := l.blobs[one.Config.Digest].decode(&s); err != nil {
		return nil, fmt.Errorf("the settings of %s: %w", found[0], err)
	}
	if s.OS != "linux" || s.Architecture != architecture {
		return nil, fmt.Errorf("the index has %s for linux/%s, and its settings are for %s/%s", found[0], architecture, s.OS, s.Architecture)
	}
	if len(s.RootFS.DiffIDs) != len(one.Layers) {
		return nil, fmt.Errorf("%s has %d layers, and its settings name %d", found[0], len(one.Layers), len(s.RootFS.DiffIDs))
	}
	image := &Image{
		Digest: found[0].String(), User: s.Config.User, Labels: s.Config.Labels,
		Entrypoint: s.Config.Entrypoint, Command: s.Config.Cmd, plain: s.RootFS.DiffIDs,
	}
	for _, d := range one.Layers {
		image.layers = append(image.layers, l.blobs[d.Digest])
	}
	image.Rest = s.Config
	image.Rest.User, image.Rest.Labels, image.Rest.Entrypoint, image.Rest.Cmd = "", nil, nil, nil
	image.Rest.ArgsEscaped = false //nolint:staticcheck // BuildKit writes it, and it says nothing on Linux
	return image, nil
}

// File is one path of an image, a folder too where a layer names it.
type File struct {
	Path   string // from the root, which is "/"
	SHA256 string // of what a regular file holds
	Link   string // what a symbolic link says
	Mode   fs.FileMode
	Size   int64
	Time   int64  // of its last change, in seconds since 1970
	Owner  string // the numbers of its user and of its group, as "0:0"
	More   string // its extended attributes, such as the rights that a program gets from its file
}

// Files gives what the image has once each layer is laid over the one below,
// in the order of the paths. The root itself is not told. What the specification
// forbids in a layer, and what engines do in two ways, is an error.
func (i *Image) Files() ([]File, error) {
	all := map[string]File{}
	for n, layer := range i.layers {
		if err := layer.unpack(i.plain[n], all); err != nil {
			return nil, fmt.Errorf("the layer %d of %s: %w", n+1, i.Digest, err)
		}
	}
	return slices.SortedFunc(maps.Values(all), func(a, b File) int { return cmp.Compare(a.Path, b.Path) }), nil
}

const (
	// whiteout begins the name of a file that takes away the one below that has
	// the rest of its name, and opaque is one that takes away all that the
	// layers below have in its folder.
	whiteout = ".wh."
	opaque   = whiteout + whiteout + ".opq"
	// maxPath is the longest path that Linux takes.
	maxPath = 4096
)

// unpack lays a layer over what is below it. The bytes of its tar have to be the
// ones that the settings name: an engine that has those already takes them, and
// does not look at the layer.
func (b blob) unpack(plain digest.Digest, below map[string]File) error {
	from, err := b.open()
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // it was only read
	var content io.Reader = from
	switch b.kind {
	case spec.MediaTypeImageLayer:
	case spec.MediaTypeImageLayerGzip:
		if content, err = gzip.NewReader(from); err != nil {
			return err
		}
	default:
		return fmt.Errorf("a layer of the kind %q is not read here", b.kind)
	}
	sum := digest.SHA256.Digester()
	content = io.TeeReader(content, sum.Hash())
	own, gone, err := entries(tar.NewReader(content))
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, content); err != nil { // what follows the end of the tar
		return err
	}
	if got := sum.Digest(); got != plain {
		return fmt.Errorf("its tar is %s, and the settings name %s", got, plain)
	}
	maps.DeleteFunc(below, func(name string, _ File) bool { return gone.has(name) || above(own, name) != "" })
	maps.Copy(below, own)
	for _, names := range []iter.Seq[string]{maps.Keys(own), maps.Keys(gone)} {
		for name := range names {
			if up := above(below, name); up != "" {
				return fmt.Errorf("%s is inside %s, which is no folder", name, up)
			}
			if gone[name] && own[name].Mode.IsDir() {
				return fmt.Errorf("%s is removed and made a folder at once, and engines differ on what is left in it", name)
			}
		}
	}
	return nil
}

// above gives the path over this one that is there and is no folder, if any.
func above(files map[string]File, name string) string {
	for up := path.Dir(name); up != "/"; up = path.Dir(up) {
		if one, ok := files[up]; ok && !one.Mode.IsDir() {
			return up
		}
	}
	return ""
}

// hidden are the paths of the layers below that a layer takes away: each one
// with all that is in it, or, with a slash at its end, what is in it alone.
type hidden map[string]bool

func (h hidden) has(name string) bool {
	if h[name] {
		return true
	}
	for name != "/" {
		name = path.Dir(name)
		if h[name] || h[within(name)] {
			return true
		}
	}
	return false
}

// within is a folder with one slash at its end, the root too.
func within(folder string) string { return strings.TrimSuffix(folder, "/") + "/" }

// entries reads the paths of one layer, and what it removes of those below.
func entries(layer *tar.Reader) (map[string]File, hidden, error) {
	own, gone := map[string]File{}, hidden{}
	for {
		header, err := layer.Next()
		if errors.Is(err, io.EOF) {
			return own, gone, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue // it is of the archive, and no file
		}
		name, err := rooted(header.Name)
		if err != nil {
			return nil, nil, err
		}
		if name == "/" {
			continue // every image has it
		}
		folder, base := path.Dir(name), path.Base(name)
		if base == opaque {
			gone[within(folder)] = true
			continue
		}
		if of, ok := strings.CutPrefix(base, whiteout); ok {
			if of == "" || of == "." || of == ".." {
				return nil, nil, fmt.Errorf("%s removes no file of its folder", name)
			}
			gone[path.Join(folder, of)] = true
			continue
		}
		if _, ok := own[name]; ok {
			return nil, nil, fmt.Errorf("%s is there twice", name)
		}
		file := File{
			Path: name, Mode: header.FileInfo().Mode(), Time: header.ModTime.Unix(),
			Owner: fmt.Sprintf("%d:%d", header.Uid, header.Gid), More: attributes(header.PAXRecords),
		}
		switch header.Typeflag {
		case tar.TypeDir, tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
		case tar.TypeReg:
			sum := digest.SHA256.Digester()
			if file.Size, err = io.Copy(sum.Hash(), layer); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", name, err)
			}
			file.SHA256 = sum.Digest().Encoded()
		case tar.TypeSymlink:
			file.Link = header.Linkname
		case tar.TypeLink: // another name of a file that this layer has already
			to, err := rooted(header.Linkname)
			if err != nil {
				return nil, nil, err
			}
			same, ok := own[to]
			if !ok || same.Mode.IsDir() {
				return nil, nil, fmt.Errorf("%s is a name of %s, which is no file that the layer has before it", name, to)
			}
			file, file.Path = same, name
		default:
			return nil, nil, fmt.Errorf("%s is of the kind %q, which no engine unpacks", name, header.Typeflag)
		}
		own[name] = file
	}
}

// attributes gives the extended ones of a file, in one order.
func attributes(records map[string]string) string {
	var all []string
	for name, value := range records {
		if of, ok := strings.CutPrefix(name, "SCHILY.xattr."); ok {
			all = append(all, fmt.Sprintf("%s=%q", of, value))
		}
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// rooted gives the path that a layer writes. One that leaves the root would be
// a file of whoever unpacks it.
func rooted(name string) (string, error) {
	if len(name) > maxPath {
		return "", fmt.Errorf("a path has %d bytes, and %d is the most", len(name), maxPath)
	}
	clean := path.Clean(strings.TrimLeft(name, "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("the path %q leaves the root", name)
	}
	return path.Join("/", clean), nil
}
