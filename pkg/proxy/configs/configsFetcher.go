package configs

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"

	logger "github.com/multiversx/mx-chain-logger-go"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

var log = logger.GetOrCreate("configs")

const (
	appNode  = "node"
	appProxy = "proxy"
)

type fetcher struct {
	gitFetcher      GitHandler
	mxChainNodeRepo string
	mxChainProxy    string
}

// NewConfigsFetcher will create a new instance of fetcher
func NewConfigsFetcher(mxChainNodeRepo, mxChainProxy string, git GitHandler) (*fetcher, error) {
	return &fetcher{
		mxChainNodeRepo: mxChainNodeRepo,
		mxChainProxy:    mxChainProxy,
		gitFetcher:      git,
	}, nil
}

// FetchProxyConfigs will try to fetch the proxy configs
func (f *fetcher) FetchProxyConfigs(info *debug.BuildInfo, pathWhereToPutConfigs string) error {
	exists, err := folderExists(pathWhereToPutConfigs)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	return f.fetchEffectiveConfigs(info, f.mxChainProxy, pathWhereToPutConfigs, appProxy)
}

// FetchNodeConfigs will try to fetch the node configs
func (f *fetcher) FetchNodeConfigs(info *debug.BuildInfo, pathWhereToPutConfigs string) error {
	exists, err := folderExists(pathWhereToPutConfigs)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	return f.fetchEffectiveConfigs(info, f.mxChainNodeRepo, pathWhereToPutConfigs, appNode)
}

func (f *fetcher) fetchConfigFolder(repo string, version string, pathWhereToSaveConfig string, app string) (resultErr error) {
	pathToRepo, err := os.MkdirTemp("", "mx-chain-configs-*")
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(pathToRepo); cleanupErr != nil {
			resultErr = errors.Join(resultErr, cleanupErr)
		}
	}()
	err = f.gitFetcher.Clone(repo, pathToRepo)
	if err != nil {
		return err
	}

	err = f.gitFetcher.Checkout(pathToRepo, version)
	if err != nil {
		return err
	}

	pathToRepoConfigs := path.Join(pathToRepo, "cmd", app, "config")
	err = publishConfigFolder(pathToRepoConfigs, pathWhereToSaveConfig)
	if err != nil {
		return err
	}

	return nil
}

// The runtime configuration source follows Go's effective compiled module,
// rather than the version on the left side of a module replacement.
func (f *fetcher) fetchEffectiveConfigs(info *debug.BuildInfo, repo, target, app string) error {
	if info == nil {
		return fmt.Errorf("missing build information for %s", repo)
	}
	modulePath := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(repo, "https://"), "http://"), ".git")
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != modulePath {
			continue
		}
		effective := dep
		if dep.Replace != nil {
			effective = dep.Replace
		}
		if filepath.IsAbs(effective.Path) && (effective.Version == "" || effective.Version == "(devel)") {
			return publishConfigFolder(filepath.Join(effective.Path, "cmd", app, "config"), target)
		}
		if !semver.IsValid(effective.Version) {
			return fmt.Errorf("unresolved configuration source for %s", modulePath)
		}
		revision := effective.Version
		if module.IsPseudoVersion(revision) {
			var err error
			revision, err = module.PseudoVersionRev(revision)
			if err != nil {
				return err
			}
		}
		sourceRepo := repo
		if dep.Replace != nil {
			sourceRepo = "https://" + effective.Path
		}
		log.Info("fetching configs for compiled module", "repo", sourceRepo, "version", revision)
		return f.fetchConfigFolder(sourceRepo, revision, target, app)
	}
	return fmt.Errorf("compiled dependency not found for %s", modulePath)
}

func folderExists(folderPath string) (bool, error) {
	info, err := os.Stat(folderPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("configuration path is not a directory: %s", folderPath)
	}
	return true, nil
}

// Publish only a complete copy. A failed copy must not leave a directory that
// FetchNodeConfigs/FetchProxyConfigs would subsequently accept as existing.
func publishConfigFolder(source, target string) (resultErr error) {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".mx-chain-configs-*")
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, os.RemoveAll(staging)) }()
	if err = copyFolderWithAllFiles(source, staging); err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if err = os.Chmod(staging, info.Mode().Perm()); err != nil {
		return err
	}
	// Preserve a directory supplied or published while this copy was prepared.
	if _, err = os.Lstat(target); err == nil {
		return fmt.Errorf("configuration target already exists: %s", target)
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(staging, target)
}
