# Report upload URL

- Report upload ID: `REPORT123`
- URL: `http://127.0.0.1:8080/api/v1/mcp-report-uploads/TOKEN456`
- Method: PUT
- Max size: 4194304 bytes
- Expires at: 2026-09-24T02:00:00Z

Send the Markdown report file in one request. The URL accepts only one upload; if the upload fails, call `request_report_upload` again for a new URL:

```sh
curl --fail-with-body -X PUT --data-binary @./path/to/report.md 'http://127.0.0.1:8080/api/v1/mcp-report-uploads/TOKEN456'
```

Then call `validate_report` with `reportUploadId` set to `REPORT123` and all consulted `inspectionIds`.
