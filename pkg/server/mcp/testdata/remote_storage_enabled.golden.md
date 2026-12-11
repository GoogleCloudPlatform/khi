# Remote Storage

- Status: ENABLED
- Provider: Object Storage
- Description: Shared remote archive storage

## Capabilities

| Capability | Supported |
| --- | --- |
| `can_list` | yes |
| `can_import` | yes |
| `can_save` | yes |
| `supports_folders` | yes |
| `supports_overwrite` | no |
| `supports_uri_lookup` | yes |

## Parameters

Pass provider parameters in the `parameters` object of remote storage tools.

| Key | Label | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `bucket` | Bucket | yes | `default-bucket` | Target storage bucket |
| `prefix` | Prefix | no |  | Optional key prefix |

## Next Steps

- Browse folders and `.khi` archives with `list_remote_files`.
- Import a remote `.khi` archive into KHI with `import_remote_inspection`.
- Save a completed local inspection (`DONE`) to remote storage with `save_inspection_to_remote`.
