# Android in containers (redroid)

The lightest Android option, but with slower graphics and no Google services.
Containers need a Linux kernel with `binder`. Docker Desktop and OrbStack don't
have it, so this uses a small [Lima](https://lima-vm.io) virtual machine.

> These steps follow [a published test on an M3 Max](https://github.com/kaeawc/simee/issues/210).
> phonecrew's containers passed their tests on a Linux computer at GitHub, but
> these steps for the Mac have not been tried with it yet.

```sh
brew install lima docker
limactl start --name=phones --cpus=6 --memory=12 template:docker-rootful
limactl shell phones sudo sh -c \
  'apt-get update && apt-get install -y linux-modules-extra-$(uname -r) && modprobe binder_linux devices=binder,hwbinder,vndbinder'
export DOCKER_HOST=$(limactl list phones --format 'unix://{{.Dir}}/sock/docker.sock')
```

Run the `modprobe` part again after the virtual machine restarts.

Then set this in `fleet.yaml`:

```yaml
android:
  engine: redroid
  container_memory_mb: 1536   # the most each phone may use
```

The virtual machine keeps the memory it is given, so 12 GB here is 12 GB less
for iPhones. Allow about 1 GB per phone plus 2 GB. Stop it with
`limactl stop phones`.
