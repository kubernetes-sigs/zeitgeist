/*
Copyright 2020 The Kubernetes Authors.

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

package upstream

import (
	"errors"
	"testing"

	"github.com/blang/semver/v4"
	gogithub "github.com/google/go-github/v88/github"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"sigs.k8s.io/release-sdk/github/githubfakes"
	"sigs.k8s.io/zeitgeist/dependency"
)

func TestUnserialiseGithub(t *testing.T) {
	validYamls := []string{
		"flavour: github\nurl: helm/helm\nconstraints: <1.0.0",
	}

	for _, valid := range validYamls {
		var u Github

		err := yaml.Unmarshal([]byte(valid), &u)
		require.NoError(t, err)
	}
}

func TestInvalidValues(t *testing.T) {
	var err error

	invalidURL := "test"
	gh := Github{
		URL: invalidURL,
	}

	_, err = gh.LatestVersion()
	require.Error(t, err)

	invalidConstraint := "invalid-constraint"
	gh2 := Github{
		URL:         "test/test",
		Constraints: invalidConstraint,
	}

	_, err = gh2.LatestVersion()
	require.Error(t, err)
}

func TestWrongRepository(t *testing.T) {
	gh := Github{
		URL: "Pluies/doesnotexist",
	}

	_, err := gh.LatestVersion()
	require.Error(t, err)
}

func TestNonExistentBranch(t *testing.T) {
	gh := Github{
		URL:    "helm/heml",
		Branch: "branch_that_does_no_exists",
	}

	_, err := gh.LatestVersion()
	if err == nil {
		t.Errorf("Failed non existent branch test. Error should not be nil")
	}
}

func TestBranchHappyPath(t *testing.T) {
	gh := Github{
		URL:    "helm/helm",
		Branch: "main",
	}

	latestVersion, err := gh.LatestVersion()
	if err != nil {
		t.Errorf("Faield github branch happy path test: %#v", err)
	}

	if latestVersion == "" {
		t.Errorf("Got an empty latestVersion")
	}
}

func TestHappyPath(t *testing.T) {
	gh := Github{
		URL: "helm/helm",
	}

	latestVersion, err := gh.LatestVersion()
	require.NoError(t, err)
	require.NotEmpty(t, latestVersion)
}

func TestSelectHighestVersionOrdered(t *testing.T) {
	gh := Github{
		URL: "helm/helm",
	}
	expectedRange, err := semver.ParseRange(DefaultSemVerConstraints)
	require.NoError(t, err)
	tags := []string{
		"v1.32.2",
		"v1.31.4",
		"v1.29.2",
	}
	v, err := selectHighestVersion(gh.Constraints, expectedRange, tags, false)
	require.NoError(t, err)
	require.Equal(t, "v1.32.2", v)
}

func TestSelectHighestVersionOrderedWithConstraints(t *testing.T) {
	gh := Github{
		URL:         "helm/helm",
		Constraints: "<1.30.0",
	}
	expectedRange, err := semver.ParseRange(gh.Constraints)
	require.NoError(t, err)
	tags := []string{
		"v1.32.2",
		"v1.31.4",
		"v1.29.2",
	}
	v, err := selectHighestVersion(gh.Constraints, expectedRange, tags, false)
	require.NoError(t, err)
	require.Equal(t, "v1.29.2", v)
}

func TestSelectHighestVersionUnorderedWithConstraints(t *testing.T) {
	gh := Github{
		URL:         "helm/helm",
		Constraints: "<1.30.0",
	}
	expectedRange, err := semver.ParseRange(gh.Constraints)
	require.NoError(t, err)
	tags := []string{
		"v1.31.4",
		"v1.29.2",
		"v1.32.2",
	}
	v, err := selectHighestVersion(gh.Constraints, expectedRange, tags, false)
	require.NoError(t, err)
	require.Equal(t, "v1.29.2", v)
}

func TestSelectHighestVersionPrereleases(t *testing.T) {
	expectedRange, err := semver.ParseRange(DefaultSemVerConstraints)
	require.NoError(t, err)
	tags := []string{"v1.31.4", "v1.32.0-rc.1", "v1.32.0-eksbuild.1"}

	v, err := selectHighestVersion("", expectedRange, tags, false)
	require.NoError(t, err)
	require.Equal(t, "v1.31.4", v)

	v, err = selectHighestVersion("", expectedRange, tags, true)
	require.NoError(t, err)
	require.Equal(t, "v1.32.0-rc.1", v)

	_, err = selectHighestVersion("", expectedRange, []string{"v1.32.0-rc.1"}, false)
	require.Error(t, err)
}

func TestGithubRandomSchemeHappyPath(t *testing.T) {
	latestVersion, err := Github{URL: "helm/helm", Scheme: dependency.Random}.LatestVersion()
	require.NoError(t, err)
	require.NotEmpty(t, latestVersion)
}

func TestListStableReleasesFollowsPages(t *testing.T) {
	release := func(tag string, prerelease bool) *gogithub.RepositoryRelease {
		return &gogithub.RepositoryRelease{TagName: &tag, Prerelease: &prerelease}
	}

	client := &githubfakes.FakeClient{}
	client.ListReleasesReturnsOnCall(0,
		[]*gogithub.RepositoryRelease{release("3.1.0", false), release("3.2.0rc1", true)},
		&gogithub.Response{NextPage: 2}, nil,
	)
	client.ListReleasesReturnsOnCall(1,
		[]*gogithub.RepositoryRelease{release("2.20.27", false)},
		&gogithub.Response{NextPage: 0}, nil,
	)

	releases, err := listReleases(client, "owner", "repo", false)
	require.NoError(t, err)

	tags := make([]string, 0, len(releases))
	for _, r := range releases {
		tags = append(tags, r.GetTagName())
	}
	require.Equal(t, []string{"3.1.0", "2.20.27"}, tags)
	require.Equal(t, 2, client.ListReleasesCallCount())

	_, _, _, firstOpts := client.ListReleasesArgsForCall(0)
	require.Equal(t, 100, firstOpts.PerPage)
	_, _, _, secondOpts := client.ListReleasesArgsForCall(1)
	require.Equal(t, 2, secondOpts.Page)
}

func TestListReleasesIncludesPrereleases(t *testing.T) {
	release := func(tag string, prerelease bool) *gogithub.RepositoryRelease {
		return &gogithub.RepositoryRelease{TagName: &tag, Prerelease: &prerelease}
	}

	client := &githubfakes.FakeClient{}
	client.ListReleasesReturns(
		[]*gogithub.RepositoryRelease{release("3.1.0", false), release("3.2.0rc1", true)},
		&gogithub.Response{NextPage: 0}, nil,
	)

	releases, err := listReleases(client, "owner", "repo", true)
	require.NoError(t, err)
	require.Len(t, releases, 2)
}

func TestListStableReleasesReturnsError(t *testing.T) {
	client := &githubfakes.FakeClient{}
	client.ListReleasesReturns(nil, nil, errors.New("boom"))

	_, err := listReleases(client, "owner", "repo", false)
	require.Error(t, err)
}
