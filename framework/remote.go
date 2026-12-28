package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
)

// SSH uses the server's OpenSSH identity and known hosts. The same transport
// powers Connections and services deployed by an app on another machine.
type SSH = managed.SSH
type Installation = managed.Host
type InstallRequest = managed.Request

// Provision installs an independent instance of the current app. Its launcher
// follows the current major series and drains the service before upgrading.
func Provision(ctx context.Context, ssh SSH, req InstallRequest) error {
	if req.Project != appstate.Project || req.Repo != Releases() || req.Repo == "" || req.Instance == "" || !req.Valid() || req.Op != "install" {
		return errors.New("A released app and a named installation are required")
	}
	platform, err := ssh.Platform(ctx, managed.Application.Docker)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	url := "https://api.github.com/repos/" + req.Repo + "/releases/tags/" + req.Project + "/v" + Version()
	get, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(get)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Release lookup: %s", resp.Status)
	}
	var release struct {
		Assets []struct {
			Name, Digest string
			URL          string `json:"browser_download_url"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&release); err != nil {
		return err
	}
	for _, a := range release.Assets {
		if a.Name != req.Project+"-launcher-"+platform {
			continue
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		sum, err := hex.DecodeString(digest)
		if !ok || err != nil || len(sum) != sha256.Size {
			return errors.New("Missing launcher checksum")
		}
		if err := ssh.InstallLauncher(ctx, req.Host, a.URL, sum); err != nil {
			return err
		}
		_, err = ssh.Manage(ctx, req)
		return err
	}
	return errors.New("No launcher for this platform")
}
