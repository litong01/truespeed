# Development environment policy

- Prefer Docker or another container for development tools, builds, and tests.
- Do not install software or dependencies on the user's host machine without
  their explicit approval. This includes Homebrew, system package managers, and
  global language-tool installs.
- If a needed tool is unavailable, first look for a containerized option. If
  containerization is not practical, explain why and ask before installing
  anything on the host.
- For builds that require a platform unavailable in containers (such as Xcode
  and iOS SDK builds), prefer GitHub-hosted runners with the required toolchain
  preinstalled rather than installing or changing the user's local environment.
- Treat Docker images and build caches as persistent disk usage. Mention large
  downloads, and remove only temporary containers or artifacts created for the
  task; do not prune shared images or caches without approval.
