# Export URL for `2026-09-24-0130-a1b2`

- URL: `http://127.0.0.1:8080/api/v1/mcp-assets/ABCDEF.khi`
- Method: GET
- Suggested filename: `prod-cluster-1.khi`
- Size: 2048 bytes
- Expires at: 2026-09-24T02:30:00Z

Download the `.khi` archive before it expires. The URL supports repeated downloads and HTTP Range requests:

```sh
curl --fail-with-body -o 'prod-cluster-1.khi' 'http://127.0.0.1:8080/api/v1/mcp-assets/ABCDEF.khi'
```
