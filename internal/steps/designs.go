package steps

import (
	"os"
	"path/filepath"
)

// pagesDesigns is ~/designs in ~/pages: a link, so the pages server lists
// and serves it.
const pagesDesigns = "~/pages/designs"

// ~/designs: what agents make with a CAD server (SolidCraft's STL, STEP,
// 3MF and .sc files), the one folder of the user's it may write to. Pages
// lists it (~/pages/designs links to it); Samba and NFS share it.

// DesignsDir is the folder, in the user's home.
const DesignsDir = "~/designs"

const designsReadme = `Designs your agents make (STL, STEP, 3MF, SolidCraft .sc): the SolidCraft
MCP server writes here, as /designs inside its container. yardo made this
folder; what's in it is yours, and stays when yardo removes anything.
`

// ensureDesigns makes ~/designs, the user's, with a README, when it isn't
// there; one that is stays as it is.
func ensureDesigns(e *Env) error {
	dir := e.Path(DesignsDir)
	if _, err := os.Stat(dir); err == nil || !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return linkDesigns(e)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	readme := filepath.Join(dir, "README.txt")
	if err := writeFile(readme, []byte(designsReadme), 0o644); err != nil {
		return err
	}
	for _, p := range []string{dir, readme} {
		if err := e.chown(p, e.UID, e.GID); err != nil {
			return err
		}
	}
	return linkDesigns(e)
}

// linkDesigns puts ~/designs in ~/pages, when both are there and ~/pages
// has no designs of its own.
func linkDesigns(e *Env) error {
	link := e.Path(pagesDesigns)
	if !designsThere(e) || designsLinked(e) {
		return nil
	}
	if fi, err := os.Stat(filepath.Dir(link)); err != nil || !fi.IsDir() {
		return nil
	}
	if _, err := os.Lstat(link); err == nil {
		return nil // something of the user's: theirs
	}
	if err := os.Symlink("../designs", link); err != nil {
		return err
	}
	return e.chown(link, e.UID, e.GID)
}

// designsLinked: ~/pages/designs is yardo's link to ~/designs.
func designsLinked(e *Env) bool {
	t, err := os.Readlink(e.Path(pagesDesigns))
	return err == nil && t == "../designs"
}

// designsThere: ~/designs is a folder.
func designsThere(e *Env) bool {
	fi, err := os.Stat(e.Path(DesignsDir))
	return err == nil && fi.IsDir()
}
