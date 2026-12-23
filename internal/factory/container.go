package factory

// containerSection tells a member of a rig-roll in Docker where it runs, what
// it can install itself and what only the owner can add. Empty natively.
func (f *Factory) containerSection() string {
	if !f.opt.Container {
		return ""
	}
	return `
## Where you run

You run in a Docker container (Debian 12), as a user without root: there is no sudo, and apt cannot install anything.

You can install for yourself: Rust with rustup (curl -sSf https://sh.rustup.rs | sh -s -- -y --no-modify-path), and packages with npm install -g, pip install and go install. They go into your home folder, which is kept when the container is replaced, and every member has them on PATH. Your project's folder and /projects are kept too; what you write elsewhere is lost. The programs the image brings (Node, npm, Go, Python, Pi, rig-roll) come first on PATH, so a copy in your home folder does not take the place of one of them.

For what needs root, such as a Debian package or a system library, ask the owner: they add the package to RIGROLL_PACKAGES, or a command to RIGROLL_SETUP, in the .env file beside compose.yaml, and then run docker compose up --build -d.
`
}
