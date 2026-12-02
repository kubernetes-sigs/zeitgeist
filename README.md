# Zeitgeist

([/ˈzaɪtɡaɪst/](https://en.wikipedia.org/wiki/Help:IPA/English)) is a language-agnostic dependency checker that keeps track of external dependencies across your project and ensure they're up-to-date.

[![Go Report Card](https://goreportcard.com/badge/sigs.k8s.io/zeitgeist)](https://goreportcard.com/report/sigs.k8s.io/zeitgeist)
[![GoDoc](https://godoc.org/sigs.k8s.io/zeitgeist?status.svg)](https://godoc.org/sigs.k8s.io/zeitgeist)

- [Rationale](#rationale)
- [What is Zeitgeist](#what-is-zeitgeist)
- [Installation](#installation)
- [Supported upstreams](#supported-upstreams)
- [Supported version schemes](#supported-version-schemes)
- [When is Zeitgeist _not_ suggested](#when-is-zeitgeist-not-suggested)
- [Naming](#naming)
- [Releasing](#releasing)
- [Credit](#credit)
- [To do](#to-do)
- [Community, discussion, contribution, and support](#community-discussion-contribution-and-support)
  - [Code of conduct](#code-of-conduct)

## Rationale

More and more projects nowadays have external dependencies, and the best way to ensure stability and reproducibility is to pin these dependencies to a specific version.

However, this leads to a new problem: the world changes around us, and new versions of these dependencies are released _all the time_.

For a simple project with a couple of dependencies, a team can usually keep up to speed by following mailing lists or Slack channels, but for larger projects this becomes a daunting task.

This problem is pretty much solved by package managers in specific programming languages (see [_When is Zeitgeist _not_ suggested_](#when-is-zeitgeist-not-suggested) below), but it remains a big issue when:

- Your project relies on packages outside your programming language of choice
- You declare infrastructure-as-code, where the "build step" is usually bespoke and dependencies are managed manually
- Dependencies do not belong in a classical "package manager" (e.g. AMI images)

## What is Zeitgeist

Zeitgeist is a tool that takes a configuration file with a list of dependencies, and ensures that:

- These dependencies versions are consistent within your project
- These dependencies are up-to-date

A Zeitgeist configuration file (usually `dependencies.yaml`) is a list of _dependencies_, referenced in files, which may or may not have an _upstream_:

```yaml
dependencies:
- name: terraform
  version: 0.12.3
  upstream:
    flavour: github
    url: hashicorp/terraform
  refPaths:
  - path: helper-image/Dockerfile
    match: TERRAFORM_VERSION
  - path: .github/actions/run.yaml
    match: terraform
- name: aws-eks-ami
  version: ami-09bbefc07310f7914
  scheme: random
  upstream:
    flavour: ami
    owner: amazon
    name: "amazon-eks-node-1.21-*"
  refPaths:
  - path: clusters.yaml
    match: workers_ami
```

Use `zeitgeist validate` to verify that the dependency version is correct in all files referenced in _`refPaths`_, and whether any newer version is available `upstream`:

![zeigeist validate](./docs/validate.png)

You can also use `zeitgeist upgrade` to go ahead and upgrade your dependencies to the latest versions detected by Zeitgeist.

## Installation

Pre-compiled binaries are available on the Releases page.

⚠️ You probably will want to use the `zeitgeist-remote` binary to get all functionalities. The `zeitgeist` binary only supports local checking of dependencies.

To build zeitgeist from source:
```bash
git clone https://github.com/kubernetes-sigs/zeitgeist.git
cd zeitgeist/
make build
```

## Supported upstreams

**Github**

The [Github upstream](upstream/github.go) looks at [releases](https://docs.github.com/en/github/administering-a-repository/releasing-projects-on-github/about-releases) from a Github repository.

Example:

```yaml
dependencies:
- name: terraform
  version: 0.15.3
  upstream:
    flavour: github
    url: hashicorp/terraform
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: terraform_version
```

For API access, you will need to set the following env var:

```console
export GITHUB_TOKEN=<YOUR_GITHUB_TOKEN>
```

**Helm**

The [Helm upstream](upstream/helm.go) looks at [chart versions](https://helm.sh/docs/topics/charts/) from a Helm repository.

Example:

```yaml
dependencies:
- name: linkerd
  version: 2.10.0
  upstream:
    flavour: helm
    repo: https://helm.linkerd.io/stable
    chart: linkerd2
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: linkerd-
```

**Gitlab**

The [Gitlab upstream](upstream/gitlab.go) looks at [releases](https://docs.gitlab.com/ee/user/project/releases/) from a Gitlab repository.

Example:
```yaml
dependencies:
- name: gitlab-agent
  version: v14.0.1
  upstream:
    flavour: gitlab
    url: gitlab-org/cluster-integration/gitlab-agent
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: GL_VERSION
```

The Gitlab API requires authentication, so you will need to set an [Access Token](https://docs.gitlab.com/ee/user/profile/personal_access_tokens.html).

When using the public `GitLab` instance at https://gitlab.com/ :

```console
export GITLAB_TOKEN=<YOUR_GITLAB_TOKEN>
```

When using a self-hosted `GitLab` instance, ie. https://my-gitlab.company.com/ :

```console
export GITLAB_PRIVATE_TOKEN=<YOUR_GITLAB_PRIVATE_TOKEN>
```

You can use in the `dependencies.yaml` both public and private GitLab instances. The only limitation today is that you can only use one private GitLab at the moment.

**AMI**

The [AMI upstream](upstream/ami.go) looks at [Amazon Machine Images](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/AMIs.html) from AWS.

Example:
```yaml
dependencies:
- name: aws-eks-ami
  version: ami-09bbefc07310f7914
  scheme: random
  upstream:
    flavour: ami
    owner: amazon
    name: "amazon-eks-node-1.21-*"
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: zeitgeist:aws-eks-ami
```

It uses the standard [go AWS SDK authentication methods](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/configure-gosdk.html) for authentication and authorization, so it can be used for both public & private AMIs.

**SSM**

The [SSM upstream](upstream/ssm.go) looks at [AWS Systems Manager Parameter Store](https://docs.aws.amazon.com/systems-manager/latest/userguide/systems-manager-parameter-store.html) from AWS.

AWS provides recommended parameters in SSM, for example for [EKS recommended AMIs](https://docs.aws.amazon.com/eks/latest/userguide/retrieve-ami-id.html).

Example:
```yaml
dependencies:
- name: aws-eks-ami-from-ssm
  version: ami-0dafeb02304897431
  scheme: random
  upstream:
    flavour: ssm
    path: "/aws/service/eks/optimized-ami/1.35/amazon-linux-2023/x86_64/standard/recommended/image_id"
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: zeitgeist:aws-eks-ami
```

**Container**

The [container upstream](upstream/container.go) talks to [OCI container registries](https://github.com/opencontainers/distribution-spec), such as Docker registries.

Example:
```yaml
dependencies:
- name: docker-in-docker
  version: 19.03.15
  upstream:
    flavour: container
    registry: hub.docker.io/docker
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: docker-dind
```

If you're connecting to a private registry, you will need to set the following env vars:

```console
export REGISTRY_USERNAME=<YOUR_REGISTRY_USERNAME>
export REGISTRY_USER_PASSWORD=<YOUR_REGISTRY_TOKEN_PASSWORD>
```

**EKS**

The [EKS](upstream/eks.go) checks for updates to [Elastic Kubernetes Service](https://aws.amazon.com/eks/), Amazon's managed Kubernetes offering.

Example:
```yaml
dependencies:
- name: eks
  version: 1.13.0
  upstream:
    flavour: eks
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: eks
```

**EKS Add-ons**

The [EKS Add-ons upstream](upstream/eksaddon.go) checks for updates to [EKS add-ons](https://docs.aws.amazon.com/eks/latest/userguide/eks-add-ons.html) (e.g. `vpc-cni`, `coredns`, `kube-proxy`, `aws-ebs-csi-driver`), via the Amazon EKS API.

By default, only the "current" version of the add-on (AWS's recommended version for the given `kubernetesVersion`) is considered. Set `latest: true` to allow upgrading to the highest available version instead.

Example:
```yaml
dependencies:
- name: vpc-cni
  version: v1.15.1-eksbuild.1
  upstream:
    flavour: eks-addon
    addonName: vpc-cni        # matches the Amazon EKS API name, get all available addons with `aws eks describe-addon-versions --query 'addons[].addonName'`
    latest: false             # optional: set to true to track the highest available version. Default is to use AWS's "current" version
    kubernetesVersion: "1.31" # optional: restrict to versions compatible with this Kubernetes version
                              # required to unambiguously resolve the "current" default version when latest=false
    constraints: "< 1.16.0-0" # optional: semver constraints
    # important note on constraints: add-ons are always versioned with a `-eksbuild.N` suffix, which makes them
    # pre-releases from a semver point of view. For example, version `1.15.1-eksbuild.1` _would pass_
    # `constraint: "<1.15.1"`. Instead, you will want to use a constraint that includes the pre-release, such as
    # `constraint: "<1.15.1-0`.
  refPaths:
  - path: testdata/zeitgeist-example/a-config-file.yaml
    match: vpc-cni
```

It uses the standard [go AWS SDK authentication methods](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/configure-gosdk.html) for authentication and authorization.

## Supported version schemes

Zeitgeist supports several version schemes:
- `semver`: [SemVer](https://semver.org/) v2, default
- `alpha`: alphanumeric ordering. A newer version is considered an update if it's alphanumerically higher, e.g. "release-d" is higher "release-c" but "release-b-update-1" wouldn't be higher than "release-c".
- `random`: any more recent version is considered an update. Useful for UUID or hash-based versioning.

Not all upstreams support all schemes! For example, AMIs have a very specific naming scheme of `ami-$id` where the id is random: they cannot be `semver`, and `alpha` doesn't make sense as the random id cannot be sorted.

`github`, `gitlab` and `container` upstreams fully support `semver` and `alpha`. `github` and `gitlab` also support `random`, using the most recently published release (tags alone are not enough, as they have no release date).

`container` cannot support `random`: the registry API doesn't expose image push dates that would allow us to get the latest release. Image creation dates are not reliable, as they're often made to a fixed date by reproducible builds.

`helm` only supports `semver`, as [Helm requires chart versions to be semver](https://helm.sh/docs/topics/charts/). Short versions such as `1.2` or `v1.2` are accepted.

## Prereleases

Zeitgeist suggests "official" releases by default, and skips prereleases such as `1.2.0-beta` or `v1.2.0-rc.1`.

The `github` upstream also skips releases marked as prereleases, and `helm` skips charts annotated with `artifacthub.io/prerelease`. The exception is `eks-addon`, whose `-eksbuild.N` suffix denotes stable builds.

If you _do_ want to include prereleases, set `prereleases: true` on a `github`, `gitlab`, `container` or `helm` upstream (`semver` scheme only):

```yaml
dependencies:
- name: metabase
  version: v0.66.0-beta
  upstream:
    flavour: container
    registry: metabase/metabase
    prereleases: true
```

### Filtering versions

With the `alpha` and `random` schemes, the `github`, `gitlab` and `container` upstreams accept an optional `filter`: a [Go regular expression](https://pkg.go.dev/regexp/syntax) that release or tag names must match to be considered. The match is unanchored, so use `^` and `$` to match whole names.

```yaml
dependencies:
- name: my-app
  version: release-2026-09-21
  scheme: alpha
  upstream:
    flavour: github
    url: my-org/my-app
    filter: ^release-
```

`filter` is not supported with `semver`. Use `constraints` instead.

See the [full documentation](https://godoc.org/sigs.k8s.io/zeitgeist/dependencies#Dependency) to see configuration options.

## When is Zeitgeist _not_ suggested

While Zeitgeist aims to be a great cross-language solution for tracking external dependencies, it won't be as well integrated as native package managers.

If your project is mainly written in one single language with a well-known and supported package manager (e.g. [`npm`](https://www.npmjs.com/), [`maven`](https://maven.apache.org/), [`rubygems`](https://rubygems.org/), [`pip`](https://pypi.org/project/pip/), [`cargo`](https://crates.io/)...), you definitely should use your package manager rather than Zeitgeist.

## Naming

[Zeitgeist](https://en.wikipedia.org/wiki/Zeitgeist), a German compound word, can be translated as "spirit of the times" and refers to _a schema of fashions or fads which prescribes what is considered to be acceptable or tasteful for an era_.

## Releasing

Releases are generated via Github Actions when a tag match `v.*` is pushed, see [here](./.github/workflows/release.yaml).

```bash
git tag v0.0.0
git push --tags
```

## Credit

Zeitgeist is inspired by [Kubernetes' script to manage external dependencies](https://groups.google.com/forum/?pli=1#!topic/kubernetes-dev/cTaYyb1a18I) and extended to include checking with upstream sources to ensure dependencies are up-to-date.

## Community, discussion, contribution, and support

Learn how to engage with the Kubernetes community on the [community page](http://kubernetes.io/community/).

You can reach the maintainers of this project at:

- [`#release-management`](https://kubernetes.slack.com/archives/CJH2GBF7Y) channel on [Kubernetes Slack](http://slack.k8s.io/)
- [Mailing List](https://groups.google.com/forum/#!forum/kubernetes-sig-release)

### Code of conduct

Participation in the Kubernetes community is governed by the [Kubernetes Code of Conduct](code-of-conduct.md).
