/*
Copyright 2023 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package dependencies checks dependencies, locally or remotely
package dependency

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/mitchellh/mapstructure"
	log "github.com/sirupsen/logrus"

	deppkg "sigs.k8s.io/zeitgeist/dependency"
	"sigs.k8s.io/zeitgeist/upstream"
)

func init() {
	deppkg.NewRemoteClient = NewRemoteClient
}

type RemoteClient struct {
	LocalClient  deppkg.Client
	AWSEC2Client EC2DescribeImagesAPI
	AWSSSMClient upstream.SSMGetParameterAPI
	AWSEKSClient upstream.EKSDescribeAddonVersionsAPI
}

type EC2DescribeImagesAPI interface {
	DescribeImages(ctx context.Context, params *ec2.DescribeImagesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
}

func NewRemoteClient() (deppkg.Client, error) {
	localClient, err := deppkg.NewLocalClient()
	if err != nil {
		return nil, err
	}
	return &RemoteClient{
		LocalClient:  localClient,
		AWSEC2Client: upstream.NewAWSClient(),
		AWSSSMClient: upstream.NewSSMClient(),
		AWSEKSClient: upstream.NewEKSClient(),
	}, nil
}

func (c *RemoteClient) LocalCheck(dependencyFilePath, basePath string) error {
	return c.LocalClient.LocalCheck(dependencyFilePath, basePath)
}

// RemoteCheck checks whether dependencies are up to date with upstream
//
// Will return an error if checking the versions upstream fails.
//
// Out-of-date dependencies will be printed out on stdout at the INFO level.
func (c *RemoteClient) RemoteCheck(dependencyFilePath string) ([]string, error) {
	externalDeps, err := deppkg.FromFile(dependencyFilePath)
	if err != nil {
		return nil, err
	}

	updates := make([]string, 0)

	versionUpdateInfos, err := c.CheckUpstreamVersions(externalDeps.Dependencies)
	if err != nil {
		return nil, err
	}

	for _, vu := range versionUpdateInfos {
		if vu.UpdateAvailable {
			updates = append(
				updates,
				fmt.Sprintf(
					"Update available for dependency %s: %s (current: %s)",
					vu.Name,
					vu.Latest.Version,
					vu.Current.Version,
				),
			)
		} else {
			log.Debugf(
				"No update available for dependency %s: %s (latest: %s)\n",
				vu.Name,
				vu.Current.Version,
				vu.Latest.Version,
			)
		}
	}

	return updates, nil
}

func (c *RemoteClient) SetVersion(dependencyFilePath, basePath, dependency, version string) error {
	return c.LocalClient.SetVersion(dependencyFilePath, basePath, dependency, version)
}

// Upgrade retrieves the most up-to-date version of the dependency and replaces
// the local version with the most up-to-date version.
//
// Will return an error if checking the versions upstream fails, or if updating
// files fails.
func (c *RemoteClient) Upgrade(dependencyFilePath, basePath string) ([]string, error) {
	externalDeps, err := deppkg.FromFile(dependencyFilePath)
	if err != nil {
		return nil, err
	}

	upgrades := make([]string, 0)

	versionUpdateInfos, err := c.CheckUpstreamVersions(externalDeps.Dependencies)
	if err != nil {
		return nil, err
	}

	for _, vu := range versionUpdateInfos {
		dependency, err := findDependencyByName(externalDeps.Dependencies, vu.Name)
		if err != nil {
			return nil, err
		}

		if vu.UpdateAvailable {
			err = upgradeDependency(basePath, dependency, &vu)
			if err != nil {
				return nil, err
			}

			dependency.Version = vu.Latest.Version

			upgrades = append(
				upgrades,
				fmt.Sprintf(
					"Upgraded dependency %s from version %s to version %s",
					vu.Name,
					vu.Current.Version,
					vu.Latest.Version,
				),
			)
		} else {
			log.Debugf(
				"No update available for dependency %s: %s (latest: %s)\n",
				vu.Name,
				vu.Current.Version,
				vu.Latest.Version,
			)
		}
	}

	// Update the dependencies file to reflect the upgrades
	err = deppkg.ToFile(dependencyFilePath, externalDeps)
	if err != nil {
		return nil, err
	}

	return upgrades, nil
}

func findDependencyByName(dependencies []*deppkg.Dependency, name string) (*deppkg.Dependency, error) {
	for _, dep := range dependencies {
		if dep.Name == name {
			return dep, nil
		}
	}
	return nil, fmt.Errorf("cannot find dependency by name: %s", name)
}

func upgradeDependency(basePath string, dependency *deppkg.Dependency, versionUpdate *deppkg.VersionUpdateInfo) error {
	log.Debugf("running upgradeDependency, versionUpdate %#v", versionUpdate)
	for _, refPath := range dependency.RefPaths {
		err := replaceInFile(basePath, refPath, versionUpdate)
		if err != nil {
			return err
		}
	}

	return nil
}

func replaceInFile(basePath string, refPath *deppkg.RefPath, versionUpdate *deppkg.VersionUpdateInfo) error {
	filename := filepath.Join(basePath, refPath.Path)
	log.Debugf("running replaceInFile, refpath is %#v, versionUpdate %#v", refPath, versionUpdate)

	matcher, err := regexp.Compile(refPath.Match)
	if err != nil {
		return fmt.Errorf("compiling regex: %w", err)
	}

	inputFile, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("reading file: %w", err)
	}

	lines := strings.Split(string(inputFile), "\n")

	for i, line := range lines {
		if matcher.MatchString(line) {
			if strings.Contains(line, versionUpdate.Current.Version) {
				log.Debugf(
					"Line %d matches expected regexp %q and version %q: %s",
					i,
					refPath.Match,
					versionUpdate.Current.Version,
					line,
				)

				// The actual upgrade:
				lines[i] = strings.ReplaceAll(line, versionUpdate.Current.Version, versionUpdate.Latest.Version)
			}
		}
	}

	upgradedFile := strings.Join(lines, "\n")

	// Finally, write the file out
	err = os.WriteFile(filename, []byte(upgradedFile), 0o644)
	if err != nil {
		return fmt.Errorf("writing file: %w", err)
	}
	return nil
}

func (c *RemoteClient) RemoteExport(dependencyFilePath string) ([]deppkg.VersionUpdate, error) {
	externalDeps, err := deppkg.FromFile(dependencyFilePath)
	if err != nil {
		return nil, err
	}

	versionUpdates := []deppkg.VersionUpdate{}

	versionUpdatesInfos, err := c.CheckUpstreamVersions(externalDeps.Dependencies)
	if err != nil {
		return nil, err
	}

	for _, vui := range versionUpdatesInfos {
		if vui.UpdateAvailable {
			versionUpdates = append(versionUpdates, deppkg.VersionUpdate{
				Name:       vui.Name,
				Version:    vui.Current.Version,
				NewVersion: vui.Latest.Version,
			})
		} else {
			log.Debugf(
				"No update available for dependency %s: %s (latest: %s)\n",
				vui.Name,
				vui.Current.Version,
				vui.Latest.Version,
			)
		}
	}
	return versionUpdates, nil
}

func (c *RemoteClient) CheckUpstreamVersions(deps []*deppkg.Dependency) ([]deppkg.VersionUpdateInfo, error) {
	versionUpdates := []deppkg.VersionUpdateInfo{}
	for _, dep := range deps {
		if dep.Upstream == nil {
			continue
		}

		up := dep.Upstream
		latestVersion := deppkg.Version{Version: dep.Version, Scheme: dep.Scheme}
		currentVersion := deppkg.Version{Version: dep.Version, Scheme: dep.Scheme}

		var err error

		// Cast the flavour from the currently unknown upstream type
		flavour := upstream.Flavour(up["flavour"])
		switch flavour {
		case upstream.DummyFlavour:
			var d upstream.Dummy

			decodeErr := decodeUpstream(up, &d)
			if decodeErr != nil {
				return nil, decodeErr
			}

			latestVersion.Version, err = d.LatestVersion()
		case upstream.GithubFlavour:
			var gh upstream.Github

			decodeErr := decodeUpstream(up, &gh)
			if decodeErr != nil {
				return nil, decodeErr
			}

			gh.Scheme = dep.Scheme

			latestVersion.Version, err = gh.LatestVersion()
		case upstream.GitLabFlavour:
			var gl upstream.GitLab

			decodeErr := decodeUpstream(up, &gl)
			if decodeErr != nil {
				return nil, decodeErr
			}

			gl.Scheme = dep.Scheme

			latestVersion.Version, err = gl.LatestVersion()
		case upstream.HelmFlavour:
			var h upstream.Helm

			decodeErr := decodeUpstream(up, &h)
			if decodeErr != nil {
				return nil, decodeErr
			}

			h.Scheme = dep.Scheme

			latestVersion.Version, err = h.LatestVersion()
		case upstream.AMIFlavour:
			var ami upstream.AMI

			decodeErr := decodeUpstream(up, &ami)
			if decodeErr != nil {
				return nil, decodeErr
			}

			ami.ServiceClient = c.AWSEC2Client

			latestVersion.Version, err = ami.LatestVersion()
		case upstream.ContainerFlavour:
			var ct upstream.Container

			decodeErr := decodeUpstream(up, &ct)
			if decodeErr != nil {
				log.Debug("errr decoding")
				return nil, decodeErr
			}

			ct.Scheme = dep.Scheme

			latestVersion.Version, err = ct.LatestVersion()
		case upstream.EKSFlavour:
			var eks upstream.EKS

			decodeErr := decodeUpstream(up, &eks)
			if decodeErr != nil {
				return nil, decodeErr
			}

			latestVersion.Version, err = eks.LatestVersion()
		case upstream.EKSAddonFlavour:
			var eksAddon upstream.EKSAddon

			decodeErr := decodeUpstream(up, &eksAddon)
			if decodeErr != nil {
				return nil, decodeErr
			}

			eksAddon.ServiceClient = c.AWSEKSClient

			latestVersion.Version, err = eksAddon.LatestVersion()
		case upstream.SSMFlavour:
			var ssm upstream.SSM

			decodeErr := decodeUpstream(up, &ssm)
			if decodeErr != nil {
				return nil, decodeErr
			}

			ssm.ServiceClient = c.AWSSSMClient

			latestVersion.Version, err = ssm.LatestVersion()
		default:
			return nil, fmt.Errorf("unknown upstream flavour '%#v' for dependency %s", flavour, dep.Name)
		}

		if err != nil {
			return nil, fmt.Errorf("dependency %s: %w", dep.Name, err)
		}

		latestVersion.Version = formatVersion(dep.Version, latestVersion.Version)

		updateAvailable, err := latestVersion.MoreSensitivelyRecentThan(currentVersion, dep.Sensitivity)
		if err != nil {
			return nil, fmt.Errorf("comparing dependency %s: %w", dep.Name, err)
		}

		versionUpdates = append(versionUpdates, deppkg.VersionUpdateInfo{
			Name:            dep.Name,
			Current:         currentVersion,
			Latest:          latestVersion,
			UpdateAvailable: updateAvailable,
		})
	}

	return versionUpdates, nil
}

// decodeUpstream decodes an upstream's configuration into its concrete type.
// Upstream values are all strings in the YAML map, so weak typing is needed
// for non-string fields, e.g. `latest: true` or `prereleases: true`.
func decodeUpstream(up map[string]string, out interface{}) error {
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		WeaklyTypedInput: true,
		Result:           out,
	})
	if err != nil {
		return err
	}
	return decoder.Decode(up)
}

// formatVersion preserves the string formatting from the template and ensures the version
// uses the same style (v-prefix).
func formatVersion(template, version string) string {
	if strings.HasPrefix(template, "v") {
		if strings.HasPrefix(version, "v") {
			return version
		}
		return "v" + version
	}
	return strings.TrimPrefix(version, "v")
}
