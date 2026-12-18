# Deploying rlp-backend

This guide is for whoever runs the server for a community. It assumes you can open a terminal and copy commands, not that you are a developer.

The server holds recordings of refugees' voices. Before any phone joins a real server, the community must have agreed the provider, the region and the wording of the consent (see the stewardship and consent templates in [rlp-docs](https://github.com/Antala/rlp-docs)). TODO: the community decides the provider and region; until then, run the server for testing only, with made-up data.

There are four ways to run it, all from the same container image:

1. **Docker on one server** (recommended): the simplest to run and to understand.
2. **Kubernetes**: if you already run a cluster.
3. **OpenTofu on Scaleway**: creates a server, a bucket and the keys for you, and then runs path 1 on it.
4. **OpenTofu on Catalyst Cloud**: creates a server and a container for you, and then runs path 1 on it; you make the keys yourself.

## Before you start

You need:

- **A domain name** you control, such as `rlp.example.org`, so phones can reach the server over HTTPS.
- **A server** with a public IP address: Ubuntu 24.04, 1 CPU, 2 GB of memory and 20 GB of disk is plenty to start. Paths 2, 3 and 4 provide their own.
- **An S3 bucket** (recommended): audio, withdrawal markers and backups go there instead of the server's disk, so they survive the server being lost. Any S3-compatible service works, such as Scaleway Object Storage. Turn versioning **off**, so a deleted recording is really gone.
- **Two people** who will be admins, each with a phone or laptop that supports passkeys.

### Secrets

The only secrets are the bucket's access key and secret key. There are no admin passwords: admins sign in with passkeys.

- Keep them in `.env` (paths 1 and 4), a Kubernetes Secret (path 2) or Scaleway Secret Manager (path 3), never in git, an issue or a message.
- If a key leaks, make a new one at your provider, put it in place, restart the backend, and delete the old one.

### The image

The image is published as `ghcr.io/antala/rlp-backend` for amd64 and arm64. Always use it by digest, such as `ghcr.io/antala/rlp-backend@sha256:…`, so you run exactly the version you chose. Each release's digest is shown in its GitHub Actions run summary.

TODO: no release has been published yet. Until then, build the image yourself on the server: `docker build -t rlp-backend:local .` in a checkout of this repository, and use `rlp-backend:local` as the image.

## Path 1: Docker on one server

### Set up

1. Install Docker and the Compose plugin: on Ubuntu 24.04, `sudo apt install docker.io docker-compose-v2`.
2. Point your domain's DNS **A record** at the server's IP address, and wait until `ping rlp.example.org` shows that address.
3. Open ports 80 and 443 to the internet in the server's firewall. Keep port 22 (SSH) open only to the addresses you work from.
4. Copy `compose.yaml`, `.env.example` and `deploy/Caddyfile` from this repository to a directory on the server, such as `/opt/rlp`, keeping `deploy/Caddyfile` in its `deploy` folder.
5. Make your settings file and keep it private:

   ```sh
   cd /opt/rlp
   cp .env.example .env
   chmod 600 .env
   ```

6. Edit `.env`: set `RLP_DOMAIN`, `RLP_IMAGE`, and, for a bucket, `RLP_BLOB=s3` and the `RLP_S3_` settings.
7. Start it:

   ```sh
   sudo docker compose up -d
   ```

8. Check it: `curl -i https://rlp.example.org/v1/device` should answer `401 Unauthorized`. That is right: the server is up and refuses anyone without a device token.

Caddy gets a certificate from Let's Encrypt by itself. It writes no access log, and drops the error logs that would name a visitor's address or the page they asked for.

The backend logs only failed requests, each by its route pattern, status and duration, and a few fixed lines such as `serving` or `backup failed`; it writes no time and no id. Docker adds its own timestamp to each of these few lines; `compose.yaml` keeps them with Docker's `local` log driver, in at most two files of 1 MB, so old lines are overwritten.

### Reach the dashboard

The dashboard is not on the internet. It listens on the server itself, on `localhost:8081`. Reach it one of two ways.

**Through an SSH tunnel** (the default):

1. On your own computer, run `ssh -L 8081:localhost:8081 you@rlp.example.org` and leave it open.
2. Open `http://localhost:8081/admin/` in your browser.

**On its own host name, from listed addresses only:**

1. Add a DNS record for, say, `admin.rlp.example.org` pointing at the server.
2. In `deploy/Caddyfile`, remove the `#` from the block at the end, and put your office's addresses after `remote_ip` in place of `203.0.113.0/24`.
3. In `.env`, set `RLP_ADMIN_DOMAIN=admin.rlp.example.org` and `RLP_ADMIN_URL=https://admin.rlp.example.org`.
4. Run `sudo docker compose up -d`.

A passkey works only at the address it was made for. If you change `RLP_ADMIN_URL`, each admin needs a new invitation.

### The first admin

```sh
sudo docker compose exec backend /rlp-backend admin invite --name "Operator" --role operator
```

This prints a link that works once, until the end of the day after it was made (UTC). Open it through the dashboard address above, and create a passkey. Invite a second admin the same way. One invitation each is enough: once signed in, each admin adds a passkey on a second device from the dashboard's Passkeys page. The roles are `operator`, `data-steward`, `privacy-officer` and `guardian`, comma-separated; the README's Dashboard section says what each can see.

### Everyday commands

Run each in `/opt/rlp`:

| To | Run |
|---|---|
| Join a new phone | `sudo docker compose exec backend /rlp-backend enrol --label "Phone 3"` (or use the dashboard's Devices page) |
| Withdraw a speaker | `sudo docker compose exec backend /rlp-backend withdraw spk-3fa29c` (or the dashboard's Withdrawals page) |
| See the logs | `sudo docker compose logs backend` |
| Take a backup now | `sudo docker compose exec backend /rlp-backend backup` |
| List open invitations | `sudo docker compose exec backend /rlp-backend admin invites` |
| Revoke an invitation | `sudo docker compose exec backend /rlp-backend admin revoke-invite --id 2` |
| List the admins | `sudo docker compose exec backend /rlp-backend admin list` |
| Remove an admin | `sudo docker compose exec backend /rlp-backend admin remove --id 3` |
| Change an admin's roles | `sudo docker compose exec backend /rlp-backend admin roles --id 3 --role data-steward,guardian` |

Label a phone with something like "Phone 3", never a person's name.

### Admins

If an invitation went to the wrong person, or its URL may have been seen by someone else, find its number with `admin invites` and run `admin revoke-invite --id N`. Its URL then shows "Invitation not found".

`admin list` shows each admin's number, name, roles and the day they were invited. An admin who accepted two invitations is listed twice.

When an admin leaves, or their passkey may be in someone else's hands, run `admin remove --id N` for each of their numbers. It deletes their passkeys and ends their sessions at once: their next click on the dashboard goes to the sign-in page, and their passkey no longer signs in. Their name stays in the audit and breach logs. To give them access again, invite them again.

`admin roles --id N --role ROLES` replaces an admin's roles with `ROLES` and ends their sessions, so they next sign in with the new roles.

Both are recorded in the audit log, a role change with the roles granted, such as `admin 7: guardian,data-steward`. Neither will remove the last admin holding a role, or take that role from them; the command names the role and stops. Invite the replacement first, or, if the server should be left without that role, add `--allow-last`.

### Update

1. Take a backup: `sudo docker compose exec backend /rlp-backend backup`.
2. Put the new release's digest in `RLP_IMAGE` in `.env`.
3. Run `sudo docker compose pull && sudo docker compose up -d`.
4. Check `https://rlp.example.org/v1/device` answers 401.

After an update, as after any restart, every admin signs in again, because the server holds when each session was last used in memory only.

To go back, put the previous digest back in `.env` and run step 3 again.

## Backups and restore

The server copies its database once when it starts and then every 24 hours, to `backups/YYYY-MM-DD.sqlite` in the blob store, and deletes copies 30 days old. So 30 days after a speaker withdraws, no backup holds them. The Withdrawals page shows that date.

Copying the database, and the rewrite that clears deleted rows from it each time the server starts, need temporary space, which SQLite keeps in memory because the container's filesystem is read-only. Memory use therefore peaks with the database's size at start-up and at each daily copy: a database of 21 MB of made-up rows peaked at about 75 MB, against about 25 MB for an empty one. Keep the memory limit (512Mi in `deploy/kubernetes`) well above that as the database grows.

Backups made before the update that applied migration 011 still hold `admin_sessions.proved_at`, the time a passkey was last used on each session, and those made before migration 013 hold `admin_sessions.expires_at` and `admin_invites.expires_at`, when each session and invitation would expire, to the second. Those made before join codes were left out of backups hold `enrolments.expires_at`, when each join code not yet used would expire, to the second. They age out with the rest, 30 days after they were made. To be rid of them sooner, delete them from the blob store, and any copy taken off the server; the database can then no longer be restored to those days.

- **With a bucket** (`RLP_BLOB=s3`), the backups are in the bucket, away from the server.
- **Without a bucket** (`RLP_BLOB=fs`), the backups are on the server's own disk, under `/data/blobs/backups` in the `data` volume, and are lost with it. Copy them off yourself, for example `sudo docker compose cp backend:/data/blobs/backups ./backups`. Treat each copy as the recordings themselves: keep it encrypted, and delete it after 30 days.

A backup holds the transcripts and consent records, not the audio. The audio stays in the blob store.

The published language pack is in neither: it lives in `pack/` in the `data` volume. A restore on the same server keeps it. After a move, or a restore on a new disk, upload the pack again on the dashboard's Language pack page, from wherever its source is kept; until then phones cannot install it.

### Restore

Restore when the database is lost or damaged.

1. Stop the backend: `sudo docker compose stop backend`. While it or any other command runs, such as `backup` or `admin`, a restore refuses to start, saying `RLP_DATA is in use, and a restore needs it to itself`. While a restore runs, the backend and every other command refuse in the same way; listing the backups is the one exception.
2. List the backups: `sudo docker compose run --rm backend restore`.
3. Restore a day: `sudo docker compose run --rm backend restore 2026-12-14`. If it fails while re-applying withdrawals or recording the restore, the database is left as it was; if it fails after that, while deleting audio, the restore is in place and the server finishes the deletion when it starts again. A restore or a backup that was killed part-way leaves a copy of the database beside it, in `.restore-*` or `.backup-*`, which the next restore or server start deletes. A server starting leaves the copy of a backup still running.
4. Start the backend: `sudo docker compose start backend`.

**Withdrawals are re-applied before anything is served.** A backup can hold a speaker who withdrew after it was taken. Each withdrawal therefore also leaves a marker, `withdrawals/<speaker>`, in the blob store. The restore command, and the server every time it starts, withdraw again every speaker with a marker, and delete their audio, before answering a single request. The restore prints how many it re-applied. Never copy an old database into place by hand while bypassing this: if you do, start the server before anyone uses it, so it re-applies the markers.

The markers live in the blob store, so a restore can re-apply only those the blob store still holds. With `RLP_BLOB=fs`, a lost disk loses the markers too; a bucket avoids this.

What a restore loses, and what to do about it:

- **Invitations revoked after the backup day.** The restored database holds them again, open until the end of the day after each was made. Run `admin invites` and revoke any of them again.
- **Uploads accepted after the backup day.** Their rows are gone, and the server deletes audio that no row names. Each restore gives the database a new restore number, and every joined phone that sees it sends again everything it may upload, so the server is complete once each phone has opened the app while online. A phone that must rejoin first (below) sends once it has rejoined. A speaker withdrawn on a phone is never sent again; only their withdrawal is. Each phone sends its audio again too, even what the server still holds, so expect every phone to upload all it may upload over whatever connection it is on.
- **Devices enrolled or rejoined after the backup day.** The restored database does not know their tokens, so their requests get `401` (or `429` for a while, if many unknown tokens arrive at once), and the phone's Settings then says the server revoked its access and to join again. On the Devices page, give a device still listed there a rejoin code, not a new join code, so it keeps its speakers; give a device not listed a new join code.
- **Join codes not yet used.** No backup holds them, so make a new one for any phone still to join.
- **Devices revoked after the backup day** are no longer revoked. Revoke them again on the Devices page.
- **Snapshots taken since the backup day** drop out of the register, so a later withdrawal will not list them. Tell the data steward, who should note them by hand.
- **Audit log entries since the backup day.** The restore itself is logged.

## Leave, or move

**To move to another server**, set up the new server as above with the same bucket, stop the old backend, take a backup on the old server (`sudo docker compose run --rm backend backup`), and restore that day on the new one. The restore makes every phone send again all it may upload, as for any restore. With `RLP_BLOB=fs`, copy the whole `data` volume instead. Upload the language pack again on the new server unless you copied the `data` volume.

**To stop running the server for good:**

1. Take a snapshot for the data steward: `sudo docker compose exec backend /rlp-backend snapshot --out /data/final.zip`, then `sudo docker compose cp backend:/data/final.zip .`. Treat it as the recordings themselves.
2. Delete everything: `sudo docker compose down -v` (this deletes the database and, with `fs`, the audio), then delete every object in the bucket and the bucket itself.
3. Whoever keeps the snapshot takes the data keeper's place, including honouring withdrawals.

## Path 2: Kubernetes

The manifests in `deploy/kubernetes` run one backend (SQLite allows only one writer), with a persistent volume, a Service and an example Ingress. The container runs as a non-root user with a read-only root filesystem and resource limits. They work on any standard Kubernetes, such as Scaleway Kapsule, OVH or Infomaniak.

1. Edit `deploy/kubernetes/configmap.yaml`: the public URL, and the bucket's endpoint, region and name. A bucket is strongly recommended here, as the backups otherwise sit on the same volume as the database.
2. Edit `deploy/kubernetes/ingress.yaml`: the host, and the class and certificate issuer your cluster uses. Turn off your ingress controller's access log for this host, and let it accept request bodies of at least 1.1 MB.
3. In `deploy/kubernetes/kustomization.yaml`, set the image to the release's digest.
4. Create the namespace and the Secret:

   ```sh
   kubectl create namespace rlp
   cp deploy/kubernetes/secret.example.yaml deploy/kubernetes/secret.yaml
   # fill in the two keys in secret.yaml; it is kept out of git
   kubectl apply -f deploy/kubernetes/secret.yaml
   ```

5. Check what will be applied, then apply it: `kubectl kustomize deploy/kubernetes`, then `kubectl apply -k deploy/kubernetes`.
6. Reach the dashboard with `kubectl -n rlp port-forward statefulset/rlp-backend 8081` and open `http://localhost:8081/admin/`. To serve it on its own host name instead, add a second Service and an Ingress limited to your addresses, and set `RLP_ADMIN_URL` to match.
7. Run commands with `kubectl -n rlp exec statefulset/rlp-backend -- /rlp-backend admin invite --name "Operator" --role operator`, and so on.
8. To restore: `kubectl -n rlp scale statefulset/rlp-backend --replicas=0`, then run a one-off pod with the same volume, Secret and ConfigMap and the arguments `restore DAY`, wait for that pod to finish, then scale back to 1. The volume is ReadWriteOnce, so a server pod scheduled on another node waits for the volume until the restore pod has finished; one on the same node exits saying `RLP_DATA is in use, and a restore needs it to itself`, and Kubernetes restarts it until the restore has finished.

## Path 3: OpenTofu on Scaleway

`deploy/tofu` creates, in one Scaleway project:

- a private bucket with versioning off, whose `backups/` objects expire after 30 days;
- an IAM application for the backend, with an API key and a bucket policy that lets only that application read, list and write objects (the admin you name may manage the bucket's settings but not read the recordings or list what the bucket holds; the object names include speaker numbers). This deny is advisory: the admin can change the bucket policy, and so remove it. It stops a mistake, not a determined admin;
- the bucket keys in Secret Manager, as the secret `rlp-backend-s3`;
- one Ubuntu instance with a public IP, a block volume for Docker's data (and so the database), and a security group open on 80 and 443, and on 22 to the ranges you list;
- on the instance, Docker and `/opt/rlp` with `compose.yaml`, the Caddyfile and an `.env` holding everything but the two keys.

This costs money every month it runs. TODO: the community decides the region, so `region` has no default.

1. Install OpenTofu (`brew install opentofu` on a Mac) and the Scaleway CLI (`brew install scw`), and run `scw init`.
2. Add your SSH public key to the Scaleway project in the console, so you can log in to the instance.
3. In `deploy/tofu`, copy `terraform.tfvars.example` to `terraform.tfvars` and fill it in. `admin_principal` is `user_id:` followed by your Scaleway user id.
4. Export your Scaleway keys as `SCW_ACCESS_KEY` and `SCW_SECRET_KEY`, then:

   ```sh
   tofu -chdir=deploy/tofu init
   tofu -chdir=deploy/tofu plan
   tofu -chdir=deploy/tofu apply
   ```

   Read the plan before you apply. The state file, `deploy/tofu/terraform.tfstate`, holds the bucket's secret key: keep it private, and never commit it.
5. Point your domain's DNS A record at the `ip_address` output.
6. Read the keys: `scw secret version access <s3_secret_id output> revision=latest`. Log in with `ssh root@<ip_address>`, put the two keys in `/opt/rlp/.env`, and start it: `cd /opt/rlp && docker compose up -d`.
7. Continue from "Reach the dashboard" in path 1.

To delete everything, first follow "Leave, or move", then run `tofu -chdir=deploy/tofu destroy`.

## Path 4: OpenTofu on Catalyst Cloud

`deploy/tofu-catalyst` creates, in one Catalyst Cloud project:

- an object storage container with versioning off, whose storage policy keeps all three copies in the instance's region rather than copying them to every region. Catalyst Cloud fixes a container's storage policy when it is created, so moving the data to another region means a new container;
- a private network with a router to `public-net`, and a security group open on 80 and 443, and on 22 to the ranges you list;
- one Ubuntu 24.04 instance booting from its own volume, a second block volume for Docker's data (and so the database), and a floating IP. Docker refuses to start until that volume is mounted on `/var/lib/docker`, so the server never runs on the boot disk; if `sudo docker compose up -d` cannot reach Docker, check `findmnt /var/lib/docker`;
- on the instance, Docker and `/opt/rlp` with `compose.yaml`, the Caddyfile and an `.env` holding everything but the two keys.

It creates no credential, so the state file holds no secret. Keep it private all the same, and never commit it.

This costs money every month it runs. TODO: the community decides the region, so `region` has no default.

How it differs from path 3:

- **The bucket's keys** are an EC2 credential, which acts with your own rights over every container in the project. Run the server in a project that holds nothing else. TODO: limit the keys to the one container.
- **Backups expire** only because the server deletes copies 30 days old. TODO: measure whether Catalyst Cloud's S3 layer accepts a lifecycle rule, and if it does, add one that expires `backups/` after 30 days.
- **`RLP_S3_REGION`** is left empty, so the server asks the service. TODO: measure the region Catalyst Cloud's S3 layer signs with, and set it in `server.tf` and here.

1. Install OpenTofu (`brew install opentofu` on a Mac) and the OpenStack CLI (`uv tool install python-openstackclient`, or `pip install python-openstackclient`).
2. In the Catalyst Cloud dashboard, choose the region and project, then under Identity, Application Credentials, create an application credential with the role `_member_` and an expiry date a few weeks out. Put it in `~/.config/openstack/clouds.yaml`:

   ```yaml
   clouds:
     rlp:
       auth_type: v3applicationcredential
       auth:
         auth_url: https://api.nz-por-1.catalystcloud.io:5000
         application_credential_id: <id>
         application_credential_secret: <secret>
       region_name: nz-por-1
       identity_api_version: 3
   ```

   Use the region you chose in both places, and keep the file private. Then run `export OS_CLOUD=rlp`.
3. In `deploy/tofu-catalyst`, copy `terraform.tfvars.example` to `terraform.tfvars` and fill it in. `ssh_public_key` is the contents of your public key file, such as `~/.ssh/id_ed25519.pub`. The container's name may not contain an underscore.
4. Run:

   ```sh
   tofu -chdir=deploy/tofu-catalyst init
   tofu -chdir=deploy/tofu-catalyst plan
   tofu -chdir=deploy/tofu-catalyst apply
   ```

   Read the plan before you apply.
5. Point your domain's DNS A record at the `ip_address` output. If your DNS provider can proxy traffic, turn that off for this record: Caddy needs the record to reach the server to get its certificate, and a proxy would see every request.
6. Make the bucket's keys: `openstack ec2 credentials create`. Log in with `ssh ubuntu@<ip_address>`, put the `access` and `secret` values in `/opt/rlp/.env` as `RLP_S3_ACCESS_KEY` and `RLP_S3_SECRET_KEY` with `sudoedit /opt/rlp/.env`, and start it: `cd /opt/rlp && sudo docker compose up -d`.
7. Continue from "Reach the dashboard" in path 1.

Update the server as in path 1's "Update". A later `tofu apply` leaves the running instance as it is, even when `compose.yaml`, the Caddyfile or `image` changes: copy a changed `compose.yaml` to `/opt/rlp` or Caddyfile to `/opt/rlp/deploy` yourself, and set a new image in `.env` as that section says. Moving to a new Ubuntu image with `tofu apply -replace=openstack_blockstorage_volume_v3.boot` rebuilds the instance on a fresh boot disk, so put the two keys in `.env` again (step 6).

To delete everything, first follow "Leave, or move", then:

1. Empty and delete the container: `openstack container delete --recursive <container output>`. `tofu destroy` refuses to delete a container that still holds objects.
2. Run `tofu -chdir=deploy/tofu-catalyst destroy`.
3. Delete the EC2 credential (`openstack ec2 credentials delete <access>`) and the application credential, and remove its entry from `clouds.yaml`.
