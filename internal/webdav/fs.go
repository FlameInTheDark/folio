package webdav

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/jackc/pgx/v5/pgxpool"
	dav "github.com/migadu/go-webdav"
)

const maxRecursiveProps = 20000

type fileSystem struct {
	drive *drive.Service
	pool  *pgxpool.Pool
}

func driveError(err error) error {
	if err == nil {
		return nil
	}
	var de *drive.Error
	if errors.As(err, &de) {
		return dav.NewHTTPError(de.Status, de)
	}
	return dav.NewHTTPError(http.StatusInternalServerError, err)
}

func isNotFoundStatus(err error) bool {
	return drive.StatusOf(err) == http.StatusNotFound
}

func canonicalDavPath(rel string, isDir bool) string {
	if rel == "" {
		return "/dav/"
	}
	if isDir {
		return "/dav/" + rel + "/"
	}
	return "/dav/" + rel
}

func infoFromNode(n nodes.Node, fullPath string) *dav.FileInfo {
	return &dav.FileInfo{
		Path:     fullPath,
		Size:     drive.NodeSize(n),
		ModTime:  n.ModifiedAt.Time.UTC(),
		IsDir:    drive.IsDir(n),
		MIMEType: drive.NodeMime(n),
		ETag:     drive.ETag(n),
	}
}

func (fs *fileSystem) statNode(ctx context.Context, userID int64, fullPath string, cached bool) (nodes.Node, string, *dav.FileInfo, error) {
	_, rel, err := davPathToRel(fullPath)
	if err != nil {
		return nodes.Node{}, "", nil, err
	}
	var n nodes.Node
	if cached {
		n, err = fs.drive.ResolveCached(ctx, userID, rel)
	} else {
		n, err = fs.drive.Resolve(ctx, userID, rel)
	}
	if err != nil {
		return nodes.Node{}, "", nil, driveError(err)
	}
	return n, rel, infoFromNode(n, canonicalDavPath(rel, drive.IsDir(n))), nil
}

func (fs *fileSystem) Stat(ctx context.Context, name string) (*dav.FileInfo, error) {
	info := requestInfoFrom(ctx)
	_, _, fi, err := fs.statNode(ctx, info.UserID, name, true)
	return fi, err
}

func (fs *fileSystem) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	info := requestInfoFrom(ctx)
	n, _, _, err := fs.statNode(ctx, info.UserID, name, true)
	if err != nil {
		return nil, err
	}
	if drive.IsDir(n) {
		return nil, dav.NewHTTPError(http.StatusMethodNotAllowed, errors.New("cannot open a folder as a file"))
	}
	reader, err := fs.drive.OpenNode(ctx, n)
	if err != nil {
		return nil, driveError(err)
	}
	return reader, nil
}

func (fs *fileSystem) ReadDir(ctx context.Context, name string, recursive bool) ([]dav.FileInfo, error) {
	info := requestInfoFrom(ctx)
	n, rel, _, err := fs.statNode(ctx, info.UserID, name, true)
	if err != nil {
		return nil, err
	}
	if !drive.IsDir(n) {
		return nil, dav.NewHTTPError(http.StatusMethodNotAllowed, errors.New("not a folder"))
	}
	out := make([]dav.FileInfo, 0)
	// The WebDAV handler expects ReadDir to include the collection itself
	// first, followed by its members.
	out = append(out, *infoFromNode(n, canonicalDavPath(rel, true)))
	if err := fs.walkChildren(ctx, info.UserID, rel, n.ID, recursive, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (fs *fileSystem) walkChildren(ctx context.Context, userID int64, parentRel string, parentID int64, recursive bool, out *[]dav.FileInfo) error {
	children, err := fs.drive.ListChildren(ctx, parentID)
	if err != nil {
		return driveError(err)
	}
	for _, child := range children {
		if len(*out) >= maxRecursiveProps {
			return dav.NewHTTPError(http.StatusInsufficientStorage, errors.New("too many resources in folder"))
		}
		childRel := child.Name
		if parentRel != "" {
			childRel = parentRel + "/" + child.Name
		}
		*out = append(*out, *infoFromNode(child, canonicalDavPath(childRel, drive.IsDir(child))))
		if recursive && drive.IsDir(child) {
			if err := fs.walkChildren(ctx, userID, childRel, child.ID, true, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func conditionErr(err error) error {
	if err == nil {
		return nil
	}
	return dav.NewHTTPError(http.StatusPreconditionFailed, err)
}

func evaluateETag(etag string, exists bool, ifMatch, ifNoneMatch dav.ConditionalMatch) error {
	if ifMatch.IsSet() {
		if !exists {
			return conditionErr(errors.New("file does not exist"))
		}
		ok, err := ifMatch.MatchETag(etag)
		if err != nil {
			return dav.NewHTTPError(http.StatusBadRequest, err)
		}
		if !ok {
			return conditionErr(errors.New("entity tag does not match"))
		}
	}
	if ifNoneMatch.IsSet() {
		if exists {
			ok, err := ifNoneMatch.MatchETagWeak(etag)
			if err != nil {
				return dav.NewHTTPError(http.StatusBadRequest, err)
			}
			if ok {
				return conditionErr(errors.New("entity tag matches"))
			}
		}
	}
	return nil
}

func evaluatePutConditions(existing *nodes.Node, ifMatch, ifNoneMatch dav.ConditionalMatch) (drive.PutConditions, error) {
	exists := existing != nil
	etag := ""
	if existing != nil {
		etag = drive.ETag(*existing)
	}
	if err := evaluateETag(etag, exists, ifMatch, ifNoneMatch); err != nil {
		return drive.PutConditions{}, err
	}
	var cond drive.PutConditions
	if ifMatch.IsSet() {
		cond.RequireExisting = true
		if existing != nil && existing.CurrentVersionID != nil {
			version := *existing.CurrentVersionID
			cond.ExpectedVersion = &version
		}
	}
	if ifNoneMatch.IsWildcard() && !exists {
		cond.RequireAbsent = true
	}
	return cond, nil
}

func (fs *fileSystem) Create(ctx context.Context, name string, body io.ReadCloser, opts *dav.CreateOptions) (*dav.FileInfo, bool, error) {
	info := requestInfoFrom(ctx)
	clean, rel, err := davPathToRel(name)
	if err != nil {
		return nil, false, err
	}
	parentNode, fileName, err := fs.drive.ResolveParent(ctx, info.UserID, rel)
	if err != nil {
		return nil, false, driveError(err)
	}
	existing, resolveErr := fs.drive.Resolve(ctx, info.UserID, rel)
	if resolveErr != nil && !isNotFoundStatus(resolveErr) {
		return nil, false, driveError(resolveErr)
	}
	if resolveErr == nil && drive.IsDir(existing) {
		return nil, false, dav.NewHTTPError(http.StatusMethodNotAllowed, errors.New("cannot overwrite a folder"))
	}
	var existingPtr *nodes.Node
	if resolveErr == nil {
		existingPtr = &existing
	}
	var ifMatch, ifNoneMatch dav.ConditionalMatch
	if opts != nil {
		ifMatch, ifNoneMatch = opts.IfMatch, opts.IfNoneMatch
	}
	cond, err := evaluatePutConditions(existingPtr, ifMatch, ifNoneMatch)
	if err != nil {
		return nil, false, err
	}
	contentLength := int64(-1)
	if info.ContentLength >= 0 {
		contentLength = info.ContentLength
	}
	node, created, err := fs.drive.PutFile(ctx, info.UserID, parentNode.ID, fileName, body, contentLength, info.ContentType, cond)
	if err != nil {
		return nil, false, driveError(err)
	}
	_, _ = fs.pool.Exec(ctx, `UPDATE node_locks SET node_id = $1::bigint
		WHERE owner_id = $2::bigint AND source = 'webdav' AND node_id IS NULL AND root_path = $3::text`,
		node.ID, info.UserID, path.Clean(clean))
	return infoFromNode(node, canonicalDavPath(rel, false)), created, nil
}

func (fs *fileSystem) Mkdir(ctx context.Context, name string) error {
	info := requestInfoFrom(ctx)
	_, rel, err := davPathToRel(name)
	if err != nil {
		return err
	}
	parentNode, folderName, err := fs.drive.ResolveParent(ctx, info.UserID, rel)
	if err != nil {
		return driveError(err)
	}
	_, err = fs.drive.Mkdir(ctx, info.UserID, parentNode.ID, folderName)
	return driveError(err)
}

func (fs *fileSystem) RemoveAll(ctx context.Context, name string, opts *dav.RemoveAllOptions) error {
	info := requestInfoFrom(ctx)
	n, _, fi, err := fs.statNode(ctx, info.UserID, name, false)
	if err != nil {
		return err
	}
	if n.Kind == nodes.NodeKindRoot {
		return dav.NewHTTPError(http.StatusForbidden, errors.New("the root cannot be deleted"))
	}
	if opts != nil {
		if err := evaluateETag(fi.ETag, true, opts.IfMatch, opts.IfNoneMatch); err != nil {
			return err
		}
	}
	return driveError(fs.drive.Delete(ctx, info.UserID, n))
}

func (fs *fileSystem) Copy(ctx context.Context, name, dest string, options *dav.CopyOptions) (bool, error) {
	info := requestInfoFrom(ctx)
	_, srcRel, err := davPathToRel(name)
	if err != nil {
		return false, err
	}
	src, err := fs.drive.Resolve(ctx, info.UserID, srcRel)
	if err != nil {
		return false, driveError(err)
	}
	_, destRel, err := davPathToRel(dest)
	if err != nil {
		return false, err
	}
	destParent, destName, err := fs.drive.ResolveParent(ctx, info.UserID, destRel)
	if err != nil {
		return false, driveError(err)
	}
	noOverwrite := options != nil && options.NoOverwrite
	noRecursive := options != nil && options.NoRecursive
	created, err := fs.drive.Copy(ctx, info.UserID, src, destParent, destName, noOverwrite, noRecursive)
	return created, driveError(err)
}

func (fs *fileSystem) Move(ctx context.Context, name, dest string, options *dav.MoveOptions) (bool, error) {
	info := requestInfoFrom(ctx)
	_, srcRel, err := davPathToRel(name)
	if err != nil {
		return false, err
	}
	src, err := fs.drive.Resolve(ctx, info.UserID, srcRel)
	if err != nil {
		return false, driveError(err)
	}
	_, destRel, err := davPathToRel(dest)
	if err != nil {
		return false, err
	}
	destParent, destName, err := fs.drive.ResolveParent(ctx, info.UserID, destRel)
	if err != nil {
		return false, driveError(err)
	}
	noOverwrite := options != nil && options.NoOverwrite
	created, err := fs.drive.Move(ctx, info.UserID, src, destParent, destName, noOverwrite)
	return created, driveError(err)
}
