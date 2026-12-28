# Generic Reporter in KHI

This directory contains the infrastructure for event reporting in Kubernetes History Inspector (KHI). This system can be used for analytics, logging, or any other event tracking needs.

## Privacy and Tracking in OSS KHI

- **No Default Tracking**: The open-source version of KHI (including pre-built images) **does not** perform any user tracking or data collection. We value user privacy and do not collect any data from your usage of the official OSS build.
- **Purpose of the Infrastructure**: The reporting interfaces and classes are included in the OSS codebase to allow developers who fork the project, as well as our internal environments, to gather usage statistics (or other telemetry) for their own users from their own deployments.
- **Customization for Forks**: If you fork this repository, you can leverage this infrastructure to record user interactions or system events within your custom KHI instances. You can do this by providing a custom implementation of `Reporter` (e.g., sending data to your own analytics backend or logging service).

## Technical Overview

The system uses Angular dependency injection to provide a pluggable reporting abstraction across the application.

- `Reporter`: The abstract base class and DI token.
- `ConsoleReporter`: A simple implementation that logs events to the console.

## Usage

### Basic Usage (Injecting and Sending Events)

Inject the `Reporter` and use the `send` method to report events.

```typescript
import { Component, inject } from "@angular/core";
import { Reporter } from "./common/reporter/reporter";

@Component({
  // ...
})
export class MyComponent {
  private reporter = inject(Reporter);

  logAction() {
    this.reporter.send({ action: "click", target: "submit-button" });
  }
}
```
