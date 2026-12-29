package rocknix

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
)

type GamelistEntry struct {
	Path  string `xml:"path"`
	Name  string `xml:"name"`
	Desc  string `xml:"desc,omitempty"`
	Image string `xml:"image,omitempty"`
}

type gamelistXML struct {
	XMLName xml.Name        `xml:"gameList"`
	Games   []GamelistEntry `xml:"game"`
}

// UpsertGamelistEntry adds or updates a <game> element in gamelist.xml atomically.
func UpsertGamelistEntry(gamelistPath, romRelPath, name, desc, imageRelPath string) error {
	if !strings.HasPrefix(romRelPath, "./") {
		romRelPath = "./" + strings.TrimPrefix(filepath.ToSlash(romRelPath), "/")
	}
	if imageRelPath != "" && !strings.HasPrefix(imageRelPath, "./") {
		imageRelPath = "./" + strings.TrimPrefix(filepath.ToSlash(imageRelPath), "/")
	}

	var gl gamelistXML
	if data, err := os.ReadFile(gamelistPath); err == nil && len(bytes.TrimSpace(data)) > 0 {
		_ = xml.Unmarshal(data, &gl)
	}

	found := false
	for i := range gl.Games {
		if gl.Games[i].Path == romRelPath {
			gl.Games[i].Name = name
			if desc != "" {
				gl.Games[i].Desc = desc
			}
			if imageRelPath != "" {
				gl.Games[i].Image = imageRelPath
			}
			found = true
			break
		}
	}
	if !found {
		gl.Games = append(gl.Games, GamelistEntry{
			Path:  romRelPath,
			Name:  name,
			Desc:  desc,
			Image: imageRelPath,
		})
	}

	body, err := xml.MarshalIndent(gl, "", "\t")
	if err != nil {
		return err
	}
	full := append([]byte(xml.Header), body...)
	full = append(full, '\n')
	return WriteFileAtomic(gamelistPath, full, 0o644)
}

// RemoveGamelistEntry removes a <game> element matching romRelPath if present.
func RemoveGamelistEntry(gamelistPath, romRelPath string) error {
	if !strings.HasPrefix(romRelPath, "./") {
		romRelPath = "./" + strings.TrimPrefix(filepath.ToSlash(romRelPath), "/")
	}
	data, err := os.ReadFile(gamelistPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var gl gamelistXML
	if err := xml.Unmarshal(data, &gl); err != nil {
		return err
	}
	var kept []GamelistEntry
	for _, g := range gl.Games {
		if g.Path != romRelPath {
			kept = append(kept, g)
		}
	}
	gl.Games = kept
	body, err := xml.MarshalIndent(gl, "", "\t")
	if err != nil {
		return err
	}
	full := append([]byte(xml.Header), body...)
	full = append(full, '\n')
	return WriteFileAtomic(gamelistPath, full, 0o644)
}
