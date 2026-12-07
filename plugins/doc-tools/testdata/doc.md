# Back up and restore

Take a full backup and restore it.

## Before you start

Stop the site first. See the [install guide](/docs/install) or run `hatamoto stop`. **Important:** keep a _copy_ of the data.

> [!NOTE]
> **Note**
>
> Backups include uploads.

> [!TIP]
> **Tip**
>
> Run it from cron.

> [!WARNING]
> **Warning**
>
> Stop the site before restoring.

> [!CAUTION]
> **Danger**
>
> Restoring replaces all data.
>
> There is no undo.

> [!NOTE]
> **Heads up**
>
> An aside works too.

### Steps

1. Create the archive.
   - Pick a folder
   - Check the free space
2. Copy it away.

```bash title="backup.sh"
set -e
tar czf out.tgz data/ "x" 42 # done
```

```sh
hatamoto restore <file>
```

| Flag | Meaning |
| --- | --- |
| `--dry` | Show only |
| --out | Target a\|b |

> Quoted advice.

\- not a list

Last paragraph.
