---
title: Host files and disk space
lede: Unused Docker images are removed on their own, administrators can browse and delete host files, and the AI assistant finds what takes space and deletes only what you approve.
icon: folder
audience: admin
glance:
  - Unused Docker images removed after a delete, a pull and every 6 hours
  - The current panel version and one before it are kept for a rollback
  - Host file manager only with RIVET_HOST_ROOT and a /:/hostfs mount
  - Every AI deletion asks first, Autopilot included
related: [operate/host-and-logs, operate/configuration, operate/ai-assistant, operate/security]
---

## Docker image cleanup

Docker keeps every image it pulled until something removes it. The panel
removes the images nothing needs any more [enforced: panel, through the Docker API]:

| When | What goes |
| --- | --- |
| An app is deleted | Its image, and every other tag of the same repository no remaining app uses (for example older date-stamped tags) |
| A container app moves to another image | The previous image, the same way |
| A container app pulls its image again | The image the tag pointed to before, once it is untagged and unused |
| Every 6 hours, and 5 minutes after start | Untagged images older than an hour; runtime, build and add-on images (such as `golang:…-alpine` or `python:3.11-alpine`) no app on the node uses |
| 5 minutes after the panel starts | Panel images older than the current version and the one before it |

What always stays:

- an image any container uses, running or stopped, the panel's or not
  (Traefik, other tools on the host);
- an image any remaining app needs, including stopped apps;
- tagged images the panel did not pull (anything you pulled or built by hand
  that no deleted app used).

Images are never removed by force. A removed runtime or build image is pulled
again the next time an app needs it. The memory of an app's previous image
lasts until the panel restarts; after a restart, the 6-hourly sweep still
removes untagged leftovers. Remote nodes clean up their own Docker the same
way (`rivet-agent -image-cleanup=false` turns it off there).

Turn it off with `RIVET_IMAGE_CLEANUP=0`.

### See and free Docker space

**Administration → Host → Docker disk** shows images, containers, volumes and
build cache with what removing unused ones would free (an estimate). **Remove
unused images** runs the cleanup now; it needs the `host.files` permission.

## Host file manager

**Administration → Host files** opens every file on the machine that runs the
panel as folders and file icons (or a list; the choice is remembered per
browser). Click selects, a double-click opens; Enter, Backspace (up), F2
(rename) and Delete work as keys. The view updates on its own every few
seconds, so changes made on the server show without reloading. Browse folders, measure folder sizes, view and edit text files (up to
1 MiB), download any file, create folders, rename or move, and delete. It
needs the `host.files` permission. [enforced: panel]

It is off until the host's file system is mounted into the panel:

```yaml
# compose.yaml, under the rivetpanel service
volumes:
  - /:/hostfs
environment:
  RIVET_HOST_ROOT: /hostfs
```

This mount is a read-write view of every file on the machine. `host.files`
can read and download every secret on it (`.env` files, SSH keys, the
panel's keys); changes are recorded in the audit log, reads and downloads
are not. Give `host.files` only to people who may administer the host
itself.

### What cannot be changed

These can be viewed but never changed, moved or deleted [enforced: panel]:

- `/` and every top-level folder itself (`/home`, `/var`, …);
- system locations: `/proc`, `/sys`, `/dev`, `/boot`, `/etc`, `/usr`, `/bin`,
  `/sbin`, `/lib*`, `/run`, `/snap`;
- Docker's and containerd's data (`/var/lib/docker`, `/var/lib/containerd`) —
  use the image cleanup instead;
- anything in, or holding, a folder a running container has bind-mounted,
  and the folder of every running Compose project (its compose and `.env`
  files);
- the panel's database, keys and workspaces, also when the panel cannot
  identify its own container (then no change is made at all);
- any path that goes through a symbolic link (open the folder it points to
  instead).

Deleting cannot be undone. Folder sizes are the space on disk, counted on the
folder's own file system; a scan stops after 2 minutes and says so.

The file manager covers the panel's own host only, not remote nodes.

## Free up space with the AI assistant

**Free up space with AI** on the Host files page asks the
[AI assistant](10-ai-assistant.md) to find what takes space. Its disk-space
tools are:

| Tool | Does |
| --- | --- |
| `host_disk_usage` | Folders' entries with the space each takes, largest first, and the disk's free space; up to 8 folders per call |
| `host_largest_files` | The largest files under a folder |
| `docker_disk_usage` | Docker's images, containers, volumes and build cache |
| `docker_cleanup` | The image cleanup above |
| `host_delete` | Deletes up to 20 paths |

It answers with an interactive card: disk and Docker figures, a table of what
can go and why, and checkboxes to pick what to delete. **Delete selected**
sends your choice back, and the deletion still asks for approval.

The assistant sees paths and sizes only, never file contents, so no host file
is sent to the AI provider. `docker_cleanup` and `host_delete` always ask you
first, showing every path and its size, even in Autopilot; the protected
locations above are refused. The panel API tool cannot reach the host file
or Docker cleanup routes, so approval cannot be bypassed. Each deletion is
recorded in the audit log.
