Error: GOOGLE_CLOUD_AUTH

- Google Cloud authentication failed or credentials have expired.
- If KHI is running locally, refresh Application Default Credentials in your local terminal:

  ```sh
  gcloud auth application-default login
  ```

- If KHI is running remotely or in a headless environment, submit a fresh OAuth2 access token to `/api.v1.AccessTokenService/UpdateAccessToken` without printing or logging the token:

  ```sh
  gcloud auth print-access-token | jq -Rs '{accessToken: sub("\n$"; "")}' | curl --fail-with-body -sS -X POST -H 'Content-Type: application/json' --data-binary @- '<KHI_BASE_URL>/api.v1.AccessTokenService/UpdateAccessToken'
  ```

- Never paste or print raw access tokens in chat or logs.
- Then call `dry_run_inspection` again.
