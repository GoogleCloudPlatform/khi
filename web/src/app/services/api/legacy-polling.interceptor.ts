/**
 * Copyright 2026 Google LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { create, Message } from '@bufbuild/protobuf';
import {
  Code,
  ConnectError,
  createClient,
  Interceptor,
  StreamRequest,
  StreamResponse,
  Transport,
} from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-web';
import {
  InspectionService,
  WatchInspectionsResponse,
  WatchInspectionsResponseSchema,
} from 'src/app/generated/api/v1/inspection_pb';
import {
  InspectionTaskGraphService,
  WatchInspectionRunTaskGraphRequest,
  WatchInspectionRunTaskGraphResponse,
  WatchInspectionRunTaskGraphResponseSchema,
} from 'src/app/generated/api/v1/inspection_task_graph_pb';
import {
  PopupService,
  WatchPopupResponse,
  WatchPopupResponseSchema,
} from 'src/app/generated/api/v1/popup_pb';
import {
  ServerStatusService,
  WatchServerStatResponse,
  WatchServerStatResponseSchema,
} from 'src/app/generated/api/v1/server_status_pb';
import {
  CreateMaskedInspectionRequest,
  CreateMaskedInspectionResponse,
  CreateMaskedInspectionResponseSchema,
  MaskService,
  WatchStringPoolIndexProgressRequest,
  WatchStringPoolIndexProgressResponse,
  WatchStringPoolIndexProgressResponseSchema,
} from 'src/app/generated/api/v1/mask_pb';
import {
  FilterTimelineRequest,
  FilterTimelineResponse,
  FilterTimelineResponseSchema,
  OpenWorkbenchRequest,
  OpenWorkbenchResponse,
  OpenWorkbenchResponseSchema,
  OpenWorkbenchResponse_Stage,
  WatchIndexProgressRequest,
  WatchIndexProgressResponse,
  WatchIndexProgressResponseSchema,
  WatchIndexProgressResponse_IndexState,
  WorkbenchService,
} from 'src/app/generated/api/v1/workbench_pb';
import {
  ImportRemoteInspectionRequest,
  ImportRemoteInspectionResponse,
  ImportRemoteInspectionResponseSchema,
  RemoteSaveConflictPolicy,
  RemoteStorageErrorCode,
  RemoteStorageService,
  SaveInspectionToRemoteRequest,
  SaveInspectionToRemoteResponse,
  SaveInspectionToRemoteResponseSchema,
} from 'src/app/generated/api/v1/remote_storage_pb';
import { ApiPathUtil } from 'src/app/services/api/api-path-util';
import { createRetryInterceptor } from 'src/app/services/api/retry.interceptor';
import {
  delayWithSignal,
  isRetryableError,
} from 'src/app/services/api/retry-util';
import { environment } from 'src/environments/environment';

/**
 * Maximum number of consecutive transient errors tolerated during polling before aborting.
 */
const MAX_CONSECUTIVE_POLL_ERRORS = 5;

/**
 * ConnectError metadata header carrying fine-grained remote storage error classification from polling responses.
 */
export const REMOTE_STORAGE_ERROR_METADATA_HEADER =
  'x-khi-remote-storage-error';

/**
 * Metadata header value indicating a remote storage out-of-scope error.
 */
export const REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE = 'out_of_scope';

/**
 * Checks whether legacy polling mode is enabled via URL query parameter or environment configuration.
 */
export function isLegacyPollingMode(): boolean {
  if (typeof window !== 'undefined') {
    const params = new URLSearchParams(window.location.search);
    if (params.get('pollLegacy') === 'true') {
      return true;
    }
  }
  return environment.usePollingLegacy ?? false;
}

/**
 * StreamToPollAdapter maps a stream request into an async iterable of response messages via unary polling.
 */
type StreamToPollAdapter = (
  req: StreamRequest,
  transport: Transport,
) => AsyncIterable<Message>;

/**
 * Retrieves the first message from an AsyncIterable stream request.
 */
async function getFirstMessage<T>(iterable: AsyncIterable<T>): Promise<T> {
  const iterator = iterable[Symbol.asyncIterator]();
  const res = await iterator.next();
  if (res.done || res.value === undefined) {
    throw new Error('No request message received.');
  }
  return res.value;
}

/**
 * Adapts WatchPopup streaming RPC to unary PullPopup calls.
 */
async function* adaptWatchPopup(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchPopupResponse> {
  const popupClient = createClient(PopupService, transport);
  let lastPopupId: string | null = null;
  while (!req.signal.aborted) {
    try {
      const res = await popupClient.pullPopup({}, { signal: req.signal });
      if (res.popup && res.popup.id !== lastPopupId) {
        lastPopupId = res.popup.id;
        yield create(WatchPopupResponseSchema, {
          event: { case: 'popup', value: res.popup },
        });
      } else if (!res.popup && lastPopupId !== null) {
        lastPopupId = null;
        yield create(WatchPopupResponseSchema, {
          event: { case: 'dismissed', value: true },
        });
      }
    } catch {
      if (req.signal.aborted) {
        return;
      }
    }
    await delayWithSignal(500, req.signal);
  }
}

/**
 * Adapts WatchServerStat streaming RPC to unary PullServerStat calls.
 */
async function* adaptWatchServerStat(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchServerStatResponse> {
  const statClient = createClient(ServerStatusService, transport);
  while (!req.signal.aborted) {
    try {
      const res = await statClient.pullServerStat({}, { signal: req.signal });
      yield create(WatchServerStatResponseSchema, {
        serverStat: res.serverStat,
      });
    } catch {
      if (req.signal.aborted) {
        return;
      }
    }
    await delayWithSignal(1000, req.signal);
  }
}

/**
 * Adapts WatchInspections streaming RPC to unary PullInspections calls.
 */
async function* adaptWatchInspections(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchInspectionsResponse> {
  const inspClient = createClient(InspectionService, transport);
  while (!req.signal.aborted) {
    try {
      const res = await inspClient.pullInspections({}, { signal: req.signal });
      yield create(WatchInspectionsResponseSchema, {
        inspections: res.inspections,
      });
    } catch {
      if (req.signal.aborted) {
        return;
      }
    }
    await delayWithSignal(500, req.signal);
  }
}

/**
 * Adapts WatchIndexProgress streaming RPC to unary PullIndexProgress calls.
 */
async function* adaptWatchIndexProgress(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchIndexProgressResponse> {
  const wbClient = createClient(WorkbenchService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as WatchIndexProgressRequest;
  while (!req.signal.aborted) {
    try {
      const res = await wbClient.pullIndexProgress(
        { workbenchId: input.workbenchId },
        {
          signal: req.signal,
        },
      );
      yield create(WatchIndexProgressResponseSchema, {
        state: res.state,
        progressPercentage: res.progressPercentage,
        message: res.message,
      });
      if (
        res.state === WatchIndexProgressResponse_IndexState.READY ||
        res.state === WatchIndexProgressResponse_IndexState.FAILED
      ) {
        return;
      }
    } catch {
      if (req.signal.aborted) {
        return;
      }
    }
    await delayWithSignal(500, req.signal);
  }
}

/**
 * Adapts WatchStringPoolIndexProgress streaming RPC to unary PullStringPoolIndexProgress calls.
 */
async function* adaptWatchStringPoolIndexProgress(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchStringPoolIndexProgressResponse> {
  const maskClient = createClient(MaskService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as WatchStringPoolIndexProgressRequest;
  while (!req.signal.aborted) {
    try {
      const res = await maskClient.pullStringPoolIndexProgress(
        { workbenchId: input.workbenchId },
        {
          signal: req.signal,
        },
      );
      yield create(WatchStringPoolIndexProgressResponseSchema, {
        state: res.state,
        progressPercentage: res.progressPercentage,
        message: res.message,
      });
      if (
        res.state === WatchIndexProgressResponse_IndexState.READY ||
        res.state === WatchIndexProgressResponse_IndexState.FAILED
      ) {
        return;
      }
    } catch {
      if (req.signal.aborted) {
        return;
      }
    }
    await delayWithSignal(500, req.signal);
  }
}

/**
 * Adapts WatchInspectionRunTaskGraph streaming RPC to unary PullInspectionRunTaskGraph calls.
 */
async function* adaptWatchInspectionRunTaskGraph(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<WatchInspectionRunTaskGraphResponse> {
  const taskGraphClient = createClient(InspectionTaskGraphService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as WatchInspectionRunTaskGraphRequest;
  let consecutiveErrors = 0;
  while (!req.signal.aborted) {
    try {
      const res = await taskGraphClient.pullInspectionRunTaskGraph(
        { inspectionId: input.inspectionId },
        { signal: req.signal },
      );
      consecutiveErrors = 0;
      yield create(WatchInspectionRunTaskGraphResponseSchema, {
        snapshot: res.snapshot,
      });
      if (res.snapshot?.isRunFinished) {
        return;
      }
    } catch (err) {
      if (req.signal.aborted) {
        return;
      }
      consecutiveErrors++;
      if (
        consecutiveErrors > MAX_CONSECUTIVE_POLL_ERRORS ||
        !isRetryableError(err)
      ) {
        throw err;
      }
      console.warn(
        `[LegacyPolling] PullInspectionRunTaskGraph transient error (${consecutiveErrors}/${MAX_CONSECUTIVE_POLL_ERRORS}):`,
        err,
      );
    }
    await delayWithSignal(1000, req.signal);
  }
}

/**
 * Adapts OpenWorkbench streaming RPC to OpenWorkbenchSync calls with cancellation support.
 */
async function* adaptOpenWorkbench(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<OpenWorkbenchResponse> {
  const wbClient = createClient(WorkbenchService, transport);
  const input = (await getFirstMessage(req.message)) as OpenWorkbenchRequest;
  let jobId = '';
  let consecutiveErrors = 0;
  try {
    while (!req.signal.aborted) {
      try {
        const res = await wbClient.openWorkbenchSync(
          {
            userId: input.userId,
            sessionId: input.sessionId,
            inspectionId: input.inspectionId,
            jobId,
          },
          { signal: req.signal },
        );
        consecutiveErrors = 0;
        jobId = res.jobId;
        yield create(OpenWorkbenchResponseSchema, {
          stage: res.stage,
          progressPercentage: res.progressPercentage,
          message: res.message,
          workbenchId: res.workbenchId,
        });
        if (res.stage === OpenWorkbenchResponse_Stage.READY) {
          return;
        }
      } catch (err) {
        if (req.signal.aborted) {
          return;
        }
        consecutiveErrors++;
        if (
          consecutiveErrors > MAX_CONSECUTIVE_POLL_ERRORS ||
          !isRetryableError(err)
        ) {
          throw err;
        }
        console.warn(
          `[LegacyPolling] OpenWorkbenchSync transient error (${consecutiveErrors}/${MAX_CONSECUTIVE_POLL_ERRORS}):`,
          err,
        );
      }
      await delayWithSignal(300, req.signal);
    }
  } finally {
    if (req.signal.aborted && jobId) {
      void wbClient.cancelOpenWorkbenchSync({
        userId: input.userId,
        sessionId: input.sessionId,
        jobId,
      });
    }
  }
}

/**
 * Adapts FilterTimeline streaming RPC to FilterTimelineSync calls with cancellation support.
 */
async function* adaptFilterTimeline(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<FilterTimelineResponse> {
  const wbClient = createClient(WorkbenchService, transport);
  const input = (await getFirstMessage(req.message)) as FilterTimelineRequest;
  let jobId = '';
  let consecutiveErrors = 0;
  try {
    while (!req.signal.aborted) {
      try {
        const pollRes = await wbClient.filterTimelineSync(
          {
            workbenchId: input.workbenchId,
            timelineQuery: jobId ? '' : input.timelineQuery,
            timelineExclusionQuery: jobId ? '' : input.timelineExclusionQuery,
            logQuery: jobId ? '' : input.logQuery,
            excludeNoLogs: jobId ? false : input.excludeNoLogs,
            filterStartTime: jobId ? undefined : input.filterStartTime,
            filterEndTime: jobId ? undefined : input.filterEndTime,
            jobId,
          },
          { signal: req.signal },
        );
        consecutiveErrors = 0;
        jobId = pollRes.jobId;
        if (pollRes.progress) {
          yield create(FilterTimelineResponseSchema, {
            payload: { case: 'progress', value: pollRes.progress },
          });
        }
        if (pollRes.isDone) {
          if (pollRes.errorMessage) {
            throw new Error(pollRes.errorMessage);
          }
          if (pollRes.result) {
            yield create(FilterTimelineResponseSchema, {
              payload: { case: 'result', value: pollRes.result },
            });
          }
          return;
        }
      } catch (err) {
        if (req.signal.aborted) {
          return;
        }
        consecutiveErrors++;
        if (
          consecutiveErrors > MAX_CONSECUTIVE_POLL_ERRORS ||
          !isRetryableError(err)
        ) {
          throw err;
        }
        console.warn(
          `[LegacyPolling] FilterTimelineSync transient error (${consecutiveErrors}/${MAX_CONSECUTIVE_POLL_ERRORS}):`,
          err,
        );
      }
      await delayWithSignal(300, req.signal);
    }
  } finally {
    if (req.signal.aborted && jobId) {
      void wbClient.cancelFilterTimelineSync({
        workbenchId: input.workbenchId,
        jobId,
      });
    }
  }
}

/**
 * Adapts CreateMaskedInspection streaming RPC to CreateMaskedInspectionSync polling calls with cancellation support.
 */
async function* adaptCreateMaskedInspection(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<CreateMaskedInspectionResponse> {
  const maskClient = createClient(MaskService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as CreateMaskedInspectionRequest;
  let jobId = '';
  let consecutiveErrors = 0;
  try {
    while (!req.signal.aborted) {
      try {
        const pollRes = await maskClient.createMaskedInspectionSync(
          {
            workbenchId: input.workbenchId,
            rules: jobId ? [] : input.rules,
            jobId,
          },
          { signal: req.signal },
        );
        consecutiveErrors = 0;
        jobId = pollRes.jobId;
        if (pollRes.progress) {
          yield create(CreateMaskedInspectionResponseSchema, {
            payload: { case: 'progress', value: pollRes.progress },
          });
        }
        if (pollRes.isDone) {
          if (pollRes.errorMessage) {
            throw new Error(pollRes.errorMessage);
          }
          if (pollRes.result) {
            yield create(CreateMaskedInspectionResponseSchema, {
              payload: { case: 'result', value: pollRes.result },
            });
          }
          return;
        }
      } catch (err) {
        if (req.signal.aborted) {
          return;
        }
        consecutiveErrors++;
        if (
          consecutiveErrors > MAX_CONSECUTIVE_POLL_ERRORS ||
          !isRetryableError(err)
        ) {
          throw err;
        }
        console.warn(
          `[LegacyPolling] CreateMaskedInspectionSync transient error (${consecutiveErrors}/${MAX_CONSECUTIVE_POLL_ERRORS}):`,
          err,
        );
      }
      await delayWithSignal(300, req.signal);
    }
  } finally {
    if (req.signal.aborted && jobId) {
      void maskClient.cancelCreateMaskedInspectionSync({
        workbenchId: input.workbenchId,
        jobId,
      });
    }
  }
}

/**
 * Maps a RemoteStorageErrorCode returned by sync polling endpoints to the matching Connect status code.
 */
function mapRemoteStorageErrorCodeToConnectCode(
  errorCode: RemoteStorageErrorCode,
): Code {
  switch (errorCode) {
    case RemoteStorageErrorCode.INVALID_ARGUMENT:
      return Code.InvalidArgument;
    case RemoteStorageErrorCode.NOT_FOUND:
      return Code.NotFound;
    case RemoteStorageErrorCode.ALREADY_EXISTS:
      return Code.AlreadyExists;
    case RemoteStorageErrorCode.PERMISSION_DENIED:
    case RemoteStorageErrorCode.OUT_OF_SCOPE:
      return Code.PermissionDenied;
    case RemoteStorageErrorCode.UNAUTHENTICATED:
      return Code.Unauthenticated;
    case RemoteStorageErrorCode.FAILED_PRECONDITION:
      return Code.FailedPrecondition;
    case RemoteStorageErrorCode.CANCELED:
      return Code.Canceled;
    case RemoteStorageErrorCode.INTERNAL:
    case RemoteStorageErrorCode.UNSPECIFIED:
    default:
      return Code.Internal;
  }
}

/**
 * Builds a ConnectError from a terminal remote storage polling error payload.
 */
function createRemoteStoragePollError(
  message: string,
  errorCode: RemoteStorageErrorCode,
): ConnectError {
  const connectCode = mapRemoteStorageErrorCodeToConnectCode(errorCode);
  if (errorCode === RemoteStorageErrorCode.OUT_OF_SCOPE) {
    return new ConnectError(message, connectCode, {
      [REMOTE_STORAGE_ERROR_METADATA_HEADER]:
        REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE,
    });
  }
  return new ConnectError(message, connectCode);
}

/**
 * Common shape of remote storage synchronous transfer polling responses.
 */
interface RemoteStorageSyncPollResponse<TProgress, TResult> {
  readonly jobId: string;
  readonly isDone: boolean;
  readonly progress?: TProgress;
  readonly result?: TResult;
  readonly errorMessage: string;
  readonly errorCode: RemoteStorageErrorCode;
}

/**
 * Configuration for polling a remote storage transfer job through unary RPCs.
 */
interface RemoteStoragePollConfig<
  TProgress,
  TResult,
  TResponse extends Message,
> {
  readonly req: StreamRequest;
  readonly methodLabel: string;
  readonly poll: (
    jobId: string,
  ) => Promise<RemoteStorageSyncPollResponse<TProgress, TResult>>;
  readonly cancel: (jobId: string) => Promise<unknown>;
  readonly toProgressResponse: (progress: TProgress) => TResponse;
  readonly toResultResponse: (result: TResult) => TResponse;
}

/**
 * Polls a remote storage transfer job with transient retry, structured error mapping, and abort cancellation.
 */
async function* pollRemoteStorageTransfer<
  TProgress,
  TResult,
  TResponse extends Message,
>(
  config: RemoteStoragePollConfig<TProgress, TResult, TResponse>,
): AsyncIterable<TResponse> {
  let jobId = '';
  let consecutiveErrors = 0;
  let isDone = false;
  try {
    while (!config.req.signal.aborted) {
      let pollRes: RemoteStorageSyncPollResponse<TProgress, TResult>;
      try {
        pollRes = await config.poll(jobId);
        consecutiveErrors = 0;
      } catch (err) {
        if (config.req.signal.aborted) {
          return;
        }
        consecutiveErrors++;
        if (
          consecutiveErrors > MAX_CONSECUTIVE_POLL_ERRORS ||
          !isRetryableError(err)
        ) {
          throw err;
        }
        console.warn(
          `[LegacyPolling] ${config.methodLabel} transient error (${consecutiveErrors}/${MAX_CONSECUTIVE_POLL_ERRORS}):`,
          err,
        );
        await delayWithSignal(300, config.req.signal);
        continue;
      }

      jobId = pollRes.jobId;
      if (pollRes.progress) {
        yield config.toProgressResponse(pollRes.progress);
      }
      if (pollRes.isDone) {
        isDone = true;
        if (pollRes.errorMessage) {
          throw createRemoteStoragePollError(
            pollRes.errorMessage,
            pollRes.errorCode,
          );
        }
        if (pollRes.result) {
          yield config.toResultResponse(pollRes.result);
        }
        return;
      }
      await delayWithSignal(300, config.req.signal);
    }
  } finally {
    if (config.req.signal.aborted && jobId && !isDone) {
      void config.cancel(jobId).catch(() => undefined);
    }
  }
}

/**
 * Adapts ImportRemoteInspection streaming RPC to ImportRemoteInspectionSync polling calls with cancellation support.
 */
async function* adaptImportRemoteInspection(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<ImportRemoteInspectionResponse> {
  const remoteClient = createClient(RemoteStorageService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as ImportRemoteInspectionRequest;

  yield* pollRemoteStorageTransfer({
    req,
    methodLabel: 'ImportRemoteInspectionSync',
    poll: (jobId) =>
      remoteClient.importRemoteInspectionSync(
        {
          entryId: jobId ? '' : input.entryId,
          uri: jobId ? '' : input.uri,
          parameters: jobId ? {} : input.parameters,
          jobId,
        },
        { signal: req.signal },
      ),
    cancel: (jobId) => remoteClient.cancelImportRemoteInspectionSync({ jobId }),
    toProgressResponse: (progress) =>
      create(ImportRemoteInspectionResponseSchema, {
        payload: { case: 'progress', value: progress },
      }),
    toResultResponse: (result) =>
      create(ImportRemoteInspectionResponseSchema, {
        payload: { case: 'result', value: result },
      }),
  });
}

/**
 * Adapts SaveInspectionToRemote streaming RPC to SaveInspectionToRemoteSync polling calls with cancellation support.
 */
async function* adaptSaveInspectionToRemote(
  req: StreamRequest,
  transport: Transport,
): AsyncIterable<SaveInspectionToRemoteResponse> {
  const remoteClient = createClient(RemoteStorageService, transport);
  const input = (await getFirstMessage(
    req.message,
  )) as SaveInspectionToRemoteRequest;

  yield* pollRemoteStorageTransfer({
    req,
    methodLabel: 'SaveInspectionToRemoteSync',
    poll: (jobId) =>
      remoteClient.saveInspectionToRemoteSync(
        {
          inspectionId: jobId ? '' : input.inspectionId,
          folderId: jobId ? '' : input.folderId,
          fileName: jobId ? '' : input.fileName,
          conflictPolicy: jobId
            ? RemoteSaveConflictPolicy.UNSPECIFIED
            : input.conflictPolicy,
          parameters: jobId ? {} : input.parameters,
          jobId,
        },
        { signal: req.signal },
      ),
    cancel: (jobId) => remoteClient.cancelSaveInspectionToRemoteSync({ jobId }),
    toProgressResponse: (progress) =>
      create(SaveInspectionToRemoteResponseSchema, {
        payload: { case: 'progress', value: progress },
      }),
    toResultResponse: (result) =>
      create(SaveInspectionToRemoteResponseSchema, {
        payload: { case: 'result', value: result },
      }),
  });
}

const STREAM_TO_POLL_ADAPTERS = new Map<string, StreamToPollAdapter>([
  ['WatchPopup', adaptWatchPopup],
  ['WatchServerStat', adaptWatchServerStat],
  ['WatchInspections', adaptWatchInspections],
  ['WatchIndexProgress', adaptWatchIndexProgress],
  ['WatchStringPoolIndexProgress', adaptWatchStringPoolIndexProgress],
  ['WatchInspectionRunTaskGraph', adaptWatchInspectionRunTaskGraph],
  ['OpenWorkbench', adaptOpenWorkbench],
  ['FilterTimeline', adaptFilterTimeline],
  ['CreateMaskedInspection', adaptCreateMaskedInspection],
  ['ImportRemoteInspection', adaptImportRemoteInspection],
  ['SaveInspectionToRemote', adaptSaveInspectionToRemote],
]);

/**
 * Creates an interceptor that transparently converts server-streaming RPCs into polling-based unary RPC calls.
 *
 * @param customUnaryTransport Optional unary transport used for polling requests, primarily for unit testing.
 * @param forceLegacyPolling Optional boolean flag overriding the default isLegacyPollingMode check.
 */
export function createLegacyPollingInterceptor(
  customUnaryTransport?: Transport,
  forceLegacyPolling?: boolean,
): Interceptor {
  const unaryTransport =
    customUnaryTransport ??
    createConnectTransport({
      baseUrl: ApiPathUtil.getServerBaseUrl(),
      useBinaryFormat: environment.production,
      interceptors: [createRetryInterceptor()],
    });

  return (next) => async (req) => {
    const isLegacy = forceLegacyPolling ?? isLegacyPollingMode();
    if (!req.stream || !isLegacy) {
      return next(req);
    }

    const adapter = STREAM_TO_POLL_ADAPTERS.get(req.method.name);
    if (!adapter) {
      return next(req);
    }

    const responseStream = adapter(req, unaryTransport);

    const response: StreamResponse = {
      stream: true,
      service: req.service,
      method: req.method,
      header: new Headers(),
      trailer: new Headers(),
      message: responseStream,
    };
    return response;
  };
}
