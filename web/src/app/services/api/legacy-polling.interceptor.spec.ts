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

import {
  create,
  DescMessage,
  DescMethodStreaming,
  DescMethodUnary,
  Message,
  MessageInitShape,
} from '@bufbuild/protobuf';
import { Timestamp, TimestampSchema } from '@bufbuild/protobuf/wkt';
import {
  Code,
  ConnectError,
  ContextValues,
  createClient,
  createContextValues,
  StreamRequest,
  StreamResponse,
  Transport,
  UnaryRequest,
  UnaryResponse,
} from '@connectrpc/connect';
import {
  InspectionListItemSchema,
  InspectionService,
  PullInspectionsResponseSchema,
} from 'src/app/generated/api/v1/inspection_pb';
import {
  InspectionRunTaskGraphSnapshotSchema,
  InspectionTaskGraphService,
  PullInspectionRunTaskGraphResponseSchema,
} from 'src/app/generated/api/v1/inspection_task_graph_pb';
import {
  PopupFormSchema,
  PopupService,
  PullPopupResponseSchema,
} from 'src/app/generated/api/v1/popup_pb';
import {
  PullServerStatResponseSchema,
  ServerStatSchema,
  ServerStatusService,
} from 'src/app/generated/api/v1/server_status_pb';
import {
  CancelCreateMaskedInspectionSyncResponseSchema,
  CreateMaskedInspectionSyncRequest,
  CreateMaskedInspectionSyncResponseSchema,
  MaskedInspectionProgressSchema,
  MaskedInspectionResultSchema,
  MaskService,
  PullStringPoolIndexProgressResponseSchema,
  StringMaskRuleSchema,
} from 'src/app/generated/api/v1/mask_pb';
import {
  CancelFilterTimelineSyncResponseSchema,
  CancelOpenWorkbenchSyncResponseSchema,
  FilterProgressSchema,
  FilterResultMode,
  FilterResultSchema,
  FilterTimelineSyncRequest,
  FilterTimelineSyncResponseSchema,
  OpenWorkbenchResponse_Stage,
  OpenWorkbenchSyncResponseSchema,
  PullIndexProgressResponseSchema,
  WatchIndexProgressResponse_IndexState,
  WorkbenchService,
} from 'src/app/generated/api/v1/workbench_pb';
import {
  CancelImportRemoteInspectionSyncRequest,
  CancelImportRemoteInspectionSyncResponseSchema,
  CancelSaveInspectionToRemoteSyncRequest,
  CancelSaveInspectionToRemoteSyncResponseSchema,
  ImportRemoteInspectionResultSchema,
  ImportRemoteInspectionSyncRequest,
  ImportRemoteInspectionSyncResponseSchema,
  RemoteSaveConflictPolicy,
  RemoteStorageEntryKind,
  RemoteStorageEntrySchema,
  RemoteStorageErrorCode,
  RemoteStorageService,
  RemoteTransferProgressSchema,
  SaveInspectionToRemoteResultSchema,
  SaveInspectionToRemoteSyncRequest,
  SaveInspectionToRemoteSyncResponseSchema,
} from 'src/app/generated/api/v1/remote_storage_pb';
import {
  createLegacyPollingInterceptor,
  isLegacyPollingMode,
  REMOTE_STORAGE_ERROR_METADATA_HEADER,
  REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE,
} from 'src/app/services/api/legacy-polling.interceptor';
import { environment } from 'src/environments/environment';

describe('LegacyPollingInterceptor', () => {
  describe('isLegacyPollingMode', () => {
    it('returns true when pollLegacy=true is present in location search', () => {
      const originalSearch = window.location.search;
      try {
        history.replaceState(null, '', '?pollLegacy=true');
        expect(isLegacyPollingMode()).toBeTrue();
      } finally {
        history.replaceState(null, '', originalSearch || '/');
      }
    });

    it('falls back to environment.usePollingLegacy when URL parameter is missing', () => {
      const originalSearch = window.location.search;
      try {
        history.replaceState(null, '', '/');
        expect(isLegacyPollingMode()).toBe(
          environment.usePollingLegacy ?? false,
        );
      } finally {
        history.replaceState(null, '', originalSearch || '/');
      }
    });
  });

  describe('interceptor behavior', () => {
    function createMockUnaryTransport(
      handler: (methodName: string, reqMsg: unknown) => Message,
    ): Transport {
      return {
        async unary<I extends DescMessage, O extends DescMessage>(
          method: DescMethodUnary<I, O>,
          _signal: AbortSignal | undefined,
          _timeoutMs: number | undefined,
          header: HeadersInit | undefined,
          message: MessageInitShape<I>,
        ): Promise<UnaryResponse<I, O>> {
          const resMsg = handler(method.name, message);
          const response = {
            stream: false as const,
            service: method.parent,
            method,
            header: new Headers(header),
            trailer: new Headers(),
            message: resMsg,
          };
          return response as UnaryResponse<I, O>;
        },
        async stream() {
          throw new Error('Streaming not supported on mock unary transport.');
        },
      };
    }

    function createMockStreamTransport(
      interceptor: ReturnType<typeof createLegacyPollingInterceptor>,
    ): Transport {
      return {
        async unary() {
          throw new Error('unary not used on stream client');
        },
        async stream<I extends DescMessage, O extends DescMessage>(
          method: DescMethodStreaming<I, O>,
          signal: AbortSignal | undefined,
          _timeoutMs: number | undefined,
          header: HeadersInit | undefined,
          message: AsyncIterable<MessageInitShape<I>>,
          contextValues: ContextValues | undefined,
        ): Promise<StreamResponse<I, O>> {
          const streamReq: StreamRequest = {
            stream: true,
            service: method.parent,
            method,
            url: `http://localhost/${method.name}`,
            requestMethod: 'POST',
            signal: signal ?? new AbortController().signal,
            header: new Headers(header),
            contextValues: contextValues ?? createContextValues(),
            message: message as AsyncIterable<Message>,
          };
          const next = async () => {
            throw new Error('next should not be called');
          };
          return (await interceptor(next)(streamReq)) as StreamResponse<I, O>;
        },
      };
    }

    it('passes through unary requests unchanged', async () => {
      const mockTransport = createMockUnaryTransport(() =>
        create(PullPopupResponseSchema, {}),
      );
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);

      let nextCalled = false;
      const next = async (req: UnaryRequest | StreamRequest) => {
        nextCalled = true;
        const resp: UnaryResponse = {
          stream: false,
          service: req.service,
          method: (req as UnaryRequest).method,
          header: new Headers(),
          trailer: new Headers(),
          message: create(PullPopupResponseSchema, {}),
        };
        return resp;
      };

      const dummyReq: UnaryRequest = {
        stream: false,
        service: PopupService,
        method: PopupService.method.pullPopup,
        url: 'http://localhost/pullPopup',
        requestMethod: 'POST',
        signal: new AbortController().signal,
        header: new Headers(),
        contextValues: createContextValues(),
        message: create(PullPopupResponseSchema, {}),
      };

      await interceptor(next)(dummyReq);
      expect(nextCalled).toBeTrue();
    });

    it('adapts WatchPopup to PullPopup polling', async () => {
      let pullCount = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullPopup') {
          pullCount++;
          if (pullCount === 1) {
            return create(PullPopupResponseSchema, {
              popup: create(PopupFormSchema, {
                id: 'popup-1',
                title: 'First Popup',
              }),
            });
          }
          if (pullCount === 2) {
            return create(PullPopupResponseSchema, {});
          }
        }
        return create(PullPopupResponseSchema, {});
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(PopupService, clientTransport);
      const abortCtrl = new AbortController();
      const events: string[] = [];

      for await (const res of client.watchPopup(
        {},
        { signal: abortCtrl.signal },
      )) {
        if (res.event.case === 'popup') {
          events.push(`popup:${res.event.value.id}`);
        } else if (res.event.case === 'dismissed') {
          events.push('dismissed');
          abortCtrl.abort();
        }
      }

      expect(events).toEqual(['popup:popup-1', 'dismissed']);
    });

    it('adapts WatchServerStat to PullServerStat polling', async () => {
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullServerStat') {
          return create(PullServerStatResponseSchema, {
            serverStat: create(ServerStatSchema, {
              cpuUsagePercentage: 45.0,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(ServerStatusService, clientTransport);
      const abortCtrl = new AbortController();
      for await (const res of client.watchServerStat(
        {},
        { signal: abortCtrl.signal },
      )) {
        expect(res.serverStat?.cpuUsagePercentage).toBe(45.0);
        abortCtrl.abort();
      }
    });

    it('adapts WatchInspections to PullInspections polling', async () => {
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullInspections') {
          return create(PullInspectionsResponseSchema, {
            inspections: [
              create(InspectionListItemSchema, {
                id: 'insp-1',
              }),
            ],
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(InspectionService, clientTransport);
      const abortCtrl = new AbortController();
      for await (const res of client.watchInspections(
        {},
        { signal: abortCtrl.signal },
      )) {
        expect(res.inspections.length).toBe(1);
        expect(res.inspections[0].id).toBe('insp-1');
        abortCtrl.abort();
      }
    });

    it('adapts WatchIndexProgress and terminates on READY', async () => {
      let callCount = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullIndexProgress') {
          callCount++;
          if (callCount === 1) {
            return create(PullIndexProgressResponseSchema, {
              state: WatchIndexProgressResponse_IndexState.BUILDING,
              progressPercentage: 50.0,
              message: 'Indexing...',
            });
          }
          return create(PullIndexProgressResponseSchema, {
            state: WatchIndexProgressResponse_IndexState.READY,
            progressPercentage: 100.0,
            message: 'Ready.',
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const states: WatchIndexProgressResponse_IndexState[] = [];
      for await (const res of client.watchIndexProgress({
        workbenchId: 'wb-1',
      })) {
        states.push(res.state);
      }

      expect(states).toEqual([
        WatchIndexProgressResponse_IndexState.BUILDING,
        WatchIndexProgressResponse_IndexState.READY,
      ]);
    });

    it('adapts WatchStringPoolIndexProgress and terminates on READY', async () => {
      let callCount = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullStringPoolIndexProgress') {
          callCount++;
          if (callCount === 1) {
            return create(PullStringPoolIndexProgressResponseSchema, {
              state: WatchIndexProgressResponse_IndexState.BUILDING,
              progressPercentage: 45.0,
              message: 'Building string pool trigram index...',
            });
          }
          return create(PullStringPoolIndexProgressResponseSchema, {
            state: WatchIndexProgressResponse_IndexState.READY,
            progressPercentage: 100.0,
            message: 'String pool search index ready.',
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(MaskService, clientTransport);
      const states: WatchIndexProgressResponse_IndexState[] = [];
      for await (const res of client.watchStringPoolIndexProgress({
        workbenchId: 'wb-1',
      })) {
        states.push(res.state);
      }

      expect(states).toEqual([
        WatchIndexProgressResponse_IndexState.BUILDING,
        WatchIndexProgressResponse_IndexState.READY,
      ]);
    });

    it('adapts WatchInspectionRunTaskGraph and terminates once the run finished', async () => {
      let callCount = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'PullInspectionRunTaskGraph') {
          callCount++;
          return create(PullInspectionRunTaskGraphResponseSchema, {
            snapshot: create(InspectionRunTaskGraphSnapshotSchema, {
              isRunFinished: callCount > 1,
              snapshotTimeUnixNano: BigInt(callCount),
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(InspectionTaskGraphService, clientTransport);
      const finishedFlags: boolean[] = [];
      for await (const res of client.watchInspectionRunTaskGraph({
        inspectionId: 'inspection-1',
      })) {
        finishedFlags.push(res.snapshot?.isRunFinished ?? false);
      }

      expect(finishedFlags).toEqual([false, true]);
    });

    it('propagates non retryable failures of WatchInspectionRunTaskGraph', async () => {
      const mockTransport = createMockUnaryTransport(() => {
        throw new ConnectError('inspection not found', Code.NotFound);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(InspectionTaskGraphService, clientTransport);

      const drainStream = async () => {
        for await (const res of client.watchInspectionRunTaskGraph({
          inspectionId: 'inspection-1',
        })) {
          fail(`Unexpected snapshot emitted: ${res.snapshot?.isRunFinished}`);
        }
      };

      await expectAsync(drainStream()).toBeRejectedWithError(
        /inspection not found/,
      );
    });

    it('adapts OpenWorkbench and sends cancellation on abort', async () => {
      let openCalls = 0;
      let canceled = false;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          openCalls++;
          return create(OpenWorkbenchSyncResponseSchema, {
            jobId: 'job-wb-open',
            stage: OpenWorkbenchResponse_Stage.READING_FILE,
            progressPercentage: 20.0,
            message: 'Reading data...',
          });
        }
        if (methodName === 'CancelOpenWorkbenchSync') {
          canceled = true;
          return create(CancelOpenWorkbenchSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const abortCtrl = new AbortController();
      for await (const res of client.openWorkbench(
        {
          userId: 'u1',
          sessionId: 's1',
          inspectionId: 'i1',
        },
        { signal: abortCtrl.signal },
      )) {
        expect(res.stage).toBe(OpenWorkbenchResponse_Stage.READING_FILE);
        abortCtrl.abort();
      }

      expect(openCalls).toBeGreaterThan(0);
      expect(canceled).toBeTrue();
    });

    it('adapts OpenWorkbench and yields stages until READY', async () => {
      let openCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          openCalls++;
          if (openCalls === 1) {
            return create(OpenWorkbenchSyncResponseSchema, {
              jobId: 'job-wb-ready',
              stage: OpenWorkbenchResponse_Stage.READING_FILE,
              progressPercentage: 20.0,
              message: 'Reading data...',
            });
          }
          return create(OpenWorkbenchSyncResponseSchema, {
            jobId: 'job-wb-ready',
            stage: OpenWorkbenchResponse_Stage.READY,
            progressPercentage: 100.0,
            message: 'Workbench ready.',
            workbenchId: 'wb-ready-1',
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const stages: OpenWorkbenchResponse_Stage[] = [];
      for await (const res of client.openWorkbench({
        userId: 'u1',
        sessionId: 's1',
        inspectionId: 'i1',
      })) {
        stages.push(res.stage);
      }

      expect(stages).toEqual([
        OpenWorkbenchResponse_Stage.READING_FILE,
        OpenWorkbenchResponse_Stage.READY,
      ]);
      expect(openCalls).toBe(2);
    });

    it('adapts FilterTimeline and sends cancellation on abort', async () => {
      let filterCalls = 0;
      let canceled = false;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'FilterTimelineSync') {
          filterCalls++;
          return create(FilterTimelineSyncResponseSchema, {
            jobId: 'job-filter-1',
            isDone: false,
            progress: create(FilterProgressSchema, {
              stageName: 'Timeline CEL',
              current: 10,
              total: 100,
            }),
          });
        }
        if (methodName === 'CancelFilterTimelineSync') {
          canceled = true;
          return create(CancelFilterTimelineSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const abortCtrl = new AbortController();
      for await (const res of client.filterTimeline(
        {
          workbenchId: 'wb-1',
        },
        { signal: abortCtrl.signal },
      )) {
        if (res.payload.case === 'progress') {
          expect(res.payload.value.stageName).toBe('Timeline CEL');
        }
        abortCtrl.abort();
      }

      expect(filterCalls).toBeGreaterThan(0);
      expect(canceled).toBeTrue();
    });

    it('adapts FilterTimeline and yields final result when done', async () => {
      let filterCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'FilterTimelineSync') {
          filterCalls++;
          if (filterCalls === 1) {
            return create(FilterTimelineSyncResponseSchema, {
              jobId: 'job-filter-done',
              isDone: false,
              progress: create(FilterProgressSchema, {
                stageName: 'Filtering',
                current: 50,
                total: 100,
              }),
            });
          }
          return create(FilterTimelineSyncResponseSchema, {
            jobId: 'job-filter-done',
            isDone: true,
            result: create(FilterResultSchema, {
              timelineMode: FilterResultMode.INCLUDE,
              logMode: FilterResultMode.INCLUDE,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const modes: FilterResultMode[] = [];
      for await (const res of client.filterTimeline({
        workbenchId: 'wb-1',
      })) {
        if (res.payload.case === 'result') {
          modes.push(res.payload.value.timelineMode);
        }
      }

      expect(modes).toEqual([FilterResultMode.INCLUDE]);
    });

    it('forwards the time range filter to FilterTimelineSync on the job-starting poll', async () => {
      const filterStartTime = create(TimestampSchema, {
        seconds: 1700000000n,
        nanos: 250000000,
      });
      const filterEndTime = create(TimestampSchema, {
        seconds: 1700003600n,
        nanos: 750000000,
      });
      const observedStartTimes: (Timestamp | undefined)[] = [];
      const observedEndTimes: (Timestamp | undefined)[] = [];
      let filterCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'FilterTimelineSync') {
          const req = reqMsg as FilterTimelineSyncRequest;
          observedStartTimes.push(req.filterStartTime);
          observedEndTimes.push(req.filterEndTime);
          filterCalls++;
          if (filterCalls === 1) {
            return create(FilterTimelineSyncResponseSchema, {
              jobId: 'job-time-range',
              isDone: false,
            });
          }
          return create(FilterTimelineSyncResponseSchema, {
            jobId: 'job-time-range',
            isDone: true,
            result: create(FilterResultSchema, {
              timelineMode: FilterResultMode.INCLUDE,
              logMode: FilterResultMode.INCLUDE,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      for await (const res of client.filterTimeline({
        workbenchId: 'wb-1',
        filterStartTime,
        filterEndTime,
      })) {
        expect(res).toBeDefined();
      }

      expect(filterCalls).toBe(2);
      // The job-starting poll must carry the range, later polls only reference the job ID.
      expect(observedStartTimes).toEqual([filterStartTime, undefined]);
      expect(observedEndTimes).toEqual([filterEndTime, undefined]);
    });

    it('survives transient 502 error during OpenWorkbench polling', async () => {
      let openCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          openCalls++;
          if (openCalls === 1) {
            throw new ConnectError('502 Bad Gateway', Code.Unavailable);
          }
          return create(OpenWorkbenchSyncResponseSchema, {
            jobId: 'job-wb-retry',
            stage: OpenWorkbenchResponse_Stage.READY,
            progressPercentage: 100.0,
            message: 'Workbench ready.',
            workbenchId: 'wb-retry-1',
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const stages: OpenWorkbenchResponse_Stage[] = [];
      for await (const res of client.openWorkbench({
        userId: 'u1',
        sessionId: 's1',
        inspectionId: 'i1',
      })) {
        stages.push(res.stage);
      }

      expect(stages).toEqual([OpenWorkbenchResponse_Stage.READY]);
      expect(openCalls).toBe(2);
    });

    it('survives transient 503 error during FilterTimeline polling', async () => {
      let filterCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'FilterTimelineSync') {
          filterCalls++;
          if (filterCalls === 1) {
            throw new ConnectError('503 Service Unavailable', Code.Unavailable);
          }
          return create(FilterTimelineSyncResponseSchema, {
            jobId: 'job-filter-retry',
            isDone: true,
            result: create(FilterResultSchema, {
              timelineMode: FilterResultMode.INCLUDE,
              logMode: FilterResultMode.INCLUDE,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const modes: FilterResultMode[] = [];
      for await (const res of client.filterTimeline({
        workbenchId: 'wb-1',
      })) {
        if (res.payload.case === 'result') {
          modes.push(res.payload.value.timelineMode);
        }
      }

      expect(modes).toEqual([FilterResultMode.INCLUDE]);
      expect(filterCalls).toBe(2);
    });

    it('aborts OpenWorkbench when consecutive errors exceed limit', async () => {
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          throw new ConnectError('502 Bad Gateway', Code.Unavailable);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);

      await expectAsync(
        (async () => {
          for await (const res of client.openWorkbench({
            userId: 'u1',
            sessionId: 's1',
            inspectionId: 'i1',
          })) {
            expect(res).toBeDefined();
          }
        })(),
      ).toBeRejectedWithError(ConnectError);
    });

    it('fails immediately on non-retryable error during OpenWorkbench polling', async () => {
      let openCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          openCalls++;
          throw new ConnectError('Invalid argument', Code.InvalidArgument);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);

      await expectAsync(
        (async () => {
          for await (const res of client.openWorkbench({
            userId: 'u1',
            sessionId: 's1',
            inspectionId: 'i1',
          })) {
            expect(res).toBeDefined();
          }
        })(),
      ).toBeRejectedWithError(ConnectError);

      expect(openCalls).toBe(1);
    });

    it('resets consecutive error counter on success after transient failure', async () => {
      let openCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'OpenWorkbenchSync') {
          openCalls++;
          if (openCalls === 1) {
            throw new ConnectError('503 Service Unavailable', Code.Unavailable);
          }
          if (openCalls === 2) {
            return create(OpenWorkbenchSyncResponseSchema, {
              stage: OpenWorkbenchResponse_Stage.INITIALIZING,
            });
          }
          if (openCalls === 3) {
            throw new ConnectError('503 Service Unavailable', Code.Unavailable);
          }
          return create(OpenWorkbenchSyncResponseSchema, {
            stage: OpenWorkbenchResponse_Stage.READY,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);
      const stages: OpenWorkbenchResponse_Stage[] = [];

      for await (const res of client.openWorkbench({
        userId: 'u1',
        sessionId: 's1',
        inspectionId: 'i1',
      })) {
        stages.push(res.stage);
      }

      expect(stages).toEqual([
        OpenWorkbenchResponse_Stage.INITIALIZING,
        OpenWorkbenchResponse_Stage.READY,
      ]);
      expect(openCalls).toBe(4);
    });

    it('aborts FilterTimeline when consecutive errors exceed limit', async () => {
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'FilterTimelineSync') {
          throw new ConnectError('503 Service Unavailable', Code.Unavailable);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(WorkbenchService, clientTransport);

      await expectAsync(
        (async () => {
          for await (const res of client.filterTimeline({
            workbenchId: 'wb-1',
          })) {
            expect(res).toBeDefined();
          }
        })(),
      ).toBeRejectedWithError(ConnectError);
    });

    it('adapts CreateMaskedInspection, sends rules only on initial poll, and yields progress and result', async () => {
      let pollCalls = 0;
      const observedRuleCounts: number[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'CreateMaskedInspectionSync') {
          const req = reqMsg as CreateMaskedInspectionSyncRequest;
          observedRuleCounts.push(req.rules?.length ?? 0);
          pollCalls++;
          if (pollCalls === 1) {
            return create(CreateMaskedInspectionSyncResponseSchema, {
              jobId: 'job-mask-1',
              isDone: false,
              progress: create(MaskedInspectionProgressSchema, {
                progressPercentage: 45,
                message: 'Masking string pool...',
              }),
            });
          }
          return create(CreateMaskedInspectionSyncResponseSchema, {
            jobId: 'job-mask-1',
            isDone: true,
            result: create(MaskedInspectionResultSchema, {
              inspectionId: 'inspection-masked-1',
              inspectionName: 'demo (Masked)',
              suggestedFilename: 'demo-masked.khi',
              fileSizeBytes: 4096n,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(MaskService, clientTransport);
      const events: string[] = [];

      for await (const res of client.createMaskedInspection({
        workbenchId: 'wb-1',
        rules: [
          create(StringMaskRuleSchema, {
            target: 'secret',
            replacement: '<masked_1>',
          }),
        ],
      })) {
        if (res.payload.case === 'progress') {
          events.push(
            `progress:${res.payload.value.progressPercentage}:${res.payload.value.message}`,
          );
        } else if (res.payload.case === 'result') {
          events.push(`result:${res.payload.value.inspectionId}`);
        }
      }

      expect(pollCalls).toBe(2);
      expect(observedRuleCounts).toEqual([1, 0]);
      expect(events).toEqual([
        'progress:45:Masking string pool...',
        'result:inspection-masked-1',
      ]);
    });

    it('adapts CreateMaskedInspection and sends cancellation on abort', async () => {
      let pollCalls = 0;
      let canceled = false;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'CreateMaskedInspectionSync') {
          pollCalls++;
          return create(CreateMaskedInspectionSyncResponseSchema, {
            jobId: 'job-mask-cancel',
            isDone: false,
            progress: create(MaskedInspectionProgressSchema, {
              progressPercentage: 25,
              message: 'Masking metadata...',
            }),
          });
        }
        if (methodName === 'CancelCreateMaskedInspectionSync') {
          canceled = true;
          return create(CancelCreateMaskedInspectionSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });

      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(MaskService, clientTransport);
      const abortCtrl = new AbortController();

      for await (const res of client.createMaskedInspection(
        {
          workbenchId: 'wb-1',
          rules: [
            create(StringMaskRuleSchema, {
              target: 'secret',
              replacement: '<masked_1>',
            }),
          ],
        },
        { signal: abortCtrl.signal },
      )) {
        expect(res.payload.case).toBe('progress');
        abortCtrl.abort();
      }

      expect(pollCalls).toBeGreaterThan(0);
      expect(canceled).toBeTrue();
    });

    // Verifies ImportRemoteInspection sends initial parameters only once and yields progress followed by result.
    it('adapts ImportRemoteInspection, sends payload only on initial poll, and yields progress and result', async () => {
      let pollCalls = 0;
      const observedRequests: {
        entryId: string;
        uri: string;
        parameters: Record<string, string>;
        jobId: string;
      }[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          const req = reqMsg as ImportRemoteInspectionSyncRequest;
          observedRequests.push({
            entryId: req.entryId,
            uri: req.uri,
            parameters: { ...req.parameters },
            jobId: req.jobId,
          });
          pollCalls++;
          if (pollCalls === 1) {
            return create(ImportRemoteInspectionSyncResponseSchema, {
              jobId: 'job-import-1',
              isDone: false,
              progress: create(RemoteTransferProgressSchema, {
                progressPercentage: 40,
                bytesTransferred: 400n,
                totalBytes: 1000n,
                message: 'Downloading archive...',
              }),
            });
          }
          return create(ImportRemoteInspectionSyncResponseSchema, {
            jobId: 'job-import-1',
            isDone: true,
            result: create(ImportRemoteInspectionResultSchema, {
              inspectionId: 'insp-remote-1',
              inspectionName: 'Remote Cluster',
              fileSizeBytes: 1000n,
              sourceEntry: create(RemoteStorageEntrySchema, {
                id: 'entry-1',
                name: 'remote.khi',
                kind: RemoteStorageEntryKind.INSPECTION_FILE,
              }),
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const events: string[] = [];

      for await (const res of client.importRemoteInspection({
        entryId: 'entry-1',
        uri: '',
        parameters: { bucket: 'logs-bucket' },
      })) {
        if (res.payload.case === 'progress') {
          events.push(
            `progress:${res.payload.value.progressPercentage}:${res.payload.value.message}`,
          );
        } else if (res.payload.case === 'result') {
          events.push(`result:${res.payload.value.inspectionId}`);
        }
      }

      expect(pollCalls).toBe(2);
      expect(observedRequests).toEqual([
        {
          entryId: 'entry-1',
          uri: '',
          parameters: { bucket: 'logs-bucket' },
          jobId: '',
        },
        {
          entryId: '',
          uri: '',
          parameters: {},
          jobId: 'job-import-1',
        },
      ]);
      expect(events).toEqual([
        'progress:40:Downloading archive...',
        'result:insp-remote-1',
      ]);
    });

    // Verifies aborting an active ImportRemoteInspection stream cancels the server polling job.
    it('adapts ImportRemoteInspection and sends CancelImportRemoteInspectionSync on abort', async () => {
      let pollCalls = 0;
      const canceledJobIds: string[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          return create(ImportRemoteInspectionSyncResponseSchema, {
            jobId: 'job-import-cancel',
            isDone: false,
            progress: create(RemoteTransferProgressSchema, {
              progressPercentage: 25,
              message: 'Downloading...',
            }),
          });
        }
        if (methodName === 'CancelImportRemoteInspectionSync') {
          const req = reqMsg as CancelImportRemoteInspectionSyncRequest;
          canceledJobIds.push(req.jobId);
          return create(CancelImportRemoteInspectionSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const abortCtrl = new AbortController();
      const observedCases: (string | undefined)[] = [];

      for await (const res of client.importRemoteInspection(
        { entryId: 'entry-cancel' },
        { signal: abortCtrl.signal },
      )) {
        observedCases.push(res.payload.case);
        abortCtrl.abort();
      }

      expect(pollCalls).toBe(1);
      expect(observedCases).toEqual(['progress']);
      expect(canceledJobIds).toEqual(['job-import-cancel']);
    });

    // Verifies a non-retryable poll failure after a job starts cancels the server polling job even without AbortSignal.
    it('cancels the server polling job when ImportRemoteInspection exits early on poll error', async () => {
      let pollCalls = 0;
      const canceledJobIds: string[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          if (pollCalls === 1) {
            return create(ImportRemoteInspectionSyncResponseSchema, {
              jobId: 'job-import-early-error',
              isDone: false,
              progress: create(RemoteTransferProgressSchema, {
                progressPercentage: 10,
                message: 'Downloading...',
              }),
            });
          }
          throw new ConnectError('poll failed', Code.InvalidArgument);
        }
        if (methodName === 'CancelImportRemoteInspectionSync') {
          const req = reqMsg as CancelImportRemoteInspectionSyncRequest;
          canceledJobIds.push(req.jobId);
          return create(CancelImportRemoteInspectionSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const received: string[] = [];

      await expectAsync(
        (async () => {
          for await (const res of client.importRemoteInspection({
            entryId: 'entry-early-error',
          })) {
            received.push(res.payload.case ?? '');
          }
        })(),
      ).toBeRejectedWithError(ConnectError);

      expect(pollCalls).toBe(2);
      expect(received).toEqual(['progress']);
      expect(canceledJobIds).toEqual(['job-import-early-error']);
    });

    // Verifies ImportRemoteInspection retries transient Unavailable poll failures and succeeds.
    it('survives transient 503 error during ImportRemoteInspection polling', async () => {
      let pollCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          if (pollCalls === 1) {
            throw new ConnectError('503 Service Unavailable', Code.Unavailable);
          }
          return create(ImportRemoteInspectionSyncResponseSchema, {
            jobId: 'job-import-retry',
            isDone: true,
            result: create(ImportRemoteInspectionResultSchema, {
              inspectionId: 'insp-retry-ok',
              inspectionName: 'Recovered',
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const importedIds: string[] = [];

      for await (const res of client.importRemoteInspection({
        entryId: 'entry-retry',
      })) {
        if (res.payload.case === 'result') {
          importedIds.push(res.payload.value.inspectionId);
        }
      }

      expect(pollCalls).toBe(2);
      expect(importedIds).toEqual(['insp-retry-ok']);
    });

    // Verifies ImportRemoteInspection aborts when consecutive transient poll errors exceed the maximum threshold.
    it('aborts ImportRemoteInspection when consecutive transient errors exceed limit', async () => {
      let pollCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          throw new ConnectError('502 Bad Gateway', Code.Unavailable);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);

      await expectAsync(
        (async () => {
          for await (const res of client.importRemoteInspection({
            entryId: 'entry-fail',
          })) {
            expect(res).toBeDefined();
          }
        })(),
      ).toBeRejectedWithError(ConnectError);
      expect(pollCalls).toBe(6);
    });

    // Verifies ImportRemoteInspection fails immediately on a non-retryable unary RPC error.
    it('fails immediately on non-retryable error during ImportRemoteInspection polling', async () => {
      let pollCalls = 0;
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          throw new ConnectError('invalid entry', Code.InvalidArgument);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);

      await expectAsync(
        (async () => {
          for await (const res of client.importRemoteInspection({
            entryId: 'bad-entry',
          })) {
            expect(res).toBeDefined();
          }
        })(),
      ).toBeRejectedWithError(ConnectError);
      expect(pollCalls).toBe(1);
    });

    // Verifies SaveInspectionToRemote sends initial metadata once and yields progress and result.
    it('adapts SaveInspectionToRemote, sends payload only on initial poll, and yields progress and result', async () => {
      let pollCalls = 0;
      const observedRequests: {
        inspectionId: string;
        folderId: string;
        fileName: string;
        conflictPolicy: RemoteSaveConflictPolicy;
        parameters: Record<string, string>;
        jobId: string;
      }[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'SaveInspectionToRemoteSync') {
          const req = reqMsg as SaveInspectionToRemoteSyncRequest;
          observedRequests.push({
            inspectionId: req.inspectionId,
            folderId: req.folderId,
            fileName: req.fileName,
            conflictPolicy: req.conflictPolicy,
            parameters: { ...req.parameters },
            jobId: req.jobId,
          });
          pollCalls++;
          if (pollCalls === 1) {
            return create(SaveInspectionToRemoteSyncResponseSchema, {
              jobId: 'job-save-1',
              isDone: false,
              progress: create(RemoteTransferProgressSchema, {
                progressPercentage: 60,
                bytesTransferred: 600n,
                totalBytes: 1000n,
                message: 'Uploading archive...',
              }),
            });
          }
          return create(SaveInspectionToRemoteSyncResponseSchema, {
            jobId: 'job-save-1',
            isDone: true,
            result: create(SaveInspectionToRemoteResultSchema, {
              savedEntry: create(RemoteStorageEntrySchema, {
                id: 'saved-entry-1',
                name: 'cluster.khi',
                kind: RemoteStorageEntryKind.INSPECTION_FILE,
              }),
              overwritten: true,
            }),
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const events: string[] = [];

      for await (const res of client.saveInspectionToRemote({
        inspectionId: 'insp-1',
        folderId: 'folder-1',
        fileName: 'cluster.khi',
        conflictPolicy: RemoteSaveConflictPolicy.OVERWRITE,
        parameters: { prefix: 'prod' },
      })) {
        if (res.payload.case === 'progress') {
          events.push(`progress:${res.payload.value.progressPercentage}`);
        } else if (res.payload.case === 'result') {
          events.push(
            `result:${res.payload.value.savedEntry?.id}:${res.payload.value.overwritten}`,
          );
        }
      }

      expect(pollCalls).toBe(2);
      expect(observedRequests).toEqual([
        {
          inspectionId: 'insp-1',
          folderId: 'folder-1',
          fileName: 'cluster.khi',
          conflictPolicy: RemoteSaveConflictPolicy.OVERWRITE,
          parameters: { prefix: 'prod' },
          jobId: '',
        },
        {
          inspectionId: '',
          folderId: '',
          fileName: '',
          conflictPolicy: RemoteSaveConflictPolicy.UNSPECIFIED,
          parameters: {},
          jobId: 'job-save-1',
        },
      ]);
      expect(events).toEqual(['progress:60', 'result:saved-entry-1:true']);
    });

    // Verifies aborting an active SaveInspectionToRemote stream cancels the server polling job.
    it('adapts SaveInspectionToRemote and sends CancelSaveInspectionToRemoteSync on abort', async () => {
      let pollCalls = 0;
      const canceledJobIds: string[] = [];
      const mockTransport = createMockUnaryTransport((methodName, reqMsg) => {
        if (methodName === 'SaveInspectionToRemoteSync') {
          pollCalls++;
          return create(SaveInspectionToRemoteSyncResponseSchema, {
            jobId: 'job-save-cancel',
            isDone: false,
            progress: create(RemoteTransferProgressSchema, {
              progressPercentage: 15,
              message: 'Uploading...',
            }),
          });
        }
        if (methodName === 'CancelSaveInspectionToRemoteSync') {
          const req = reqMsg as CancelSaveInspectionToRemoteSyncRequest;
          canceledJobIds.push(req.jobId);
          return create(CancelSaveInspectionToRemoteSyncResponseSchema, {
            canceled: true,
          });
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const abortCtrl = new AbortController();

      for await (const res of client.saveInspectionToRemote(
        {
          inspectionId: 'insp-1',
          folderId: 'folder-1',
          fileName: 'cluster.khi',
          conflictPolicy: RemoteSaveConflictPolicy.FAIL,
        },
        { signal: abortCtrl.signal },
      )) {
        expect(res.payload.case).toBe('progress');
        abortCtrl.abort();
      }

      expect(pollCalls).toBe(1);
      expect(canceledJobIds).toEqual(['job-save-cancel']);
    });

    // Verifies terminal SaveInspectionToRemoteSync errors map RemoteStorageErrorCode to the matching ConnectError code.
    it('maps terminal RemoteStorageErrorCode values to matching ConnectError codes', async () => {
      const errorCases: readonly {
        readonly protoCode: RemoteStorageErrorCode;
        readonly expectedCode: Code;
        readonly expectOutOfScopeMetadata: boolean;
      }[] = [
        {
          protoCode: RemoteStorageErrorCode.ALREADY_EXISTS,
          expectedCode: Code.AlreadyExists,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.PERMISSION_DENIED,
          expectedCode: Code.PermissionDenied,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.OUT_OF_SCOPE,
          expectedCode: Code.PermissionDenied,
          expectOutOfScopeMetadata: true,
        },
        {
          protoCode: RemoteStorageErrorCode.NOT_FOUND,
          expectedCode: Code.NotFound,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.UNAUTHENTICATED,
          expectedCode: Code.Unauthenticated,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.INVALID_ARGUMENT,
          expectedCode: Code.InvalidArgument,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.FAILED_PRECONDITION,
          expectedCode: Code.FailedPrecondition,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.CANCELED,
          expectedCode: Code.Canceled,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.INTERNAL,
          expectedCode: Code.Internal,
          expectOutOfScopeMetadata: false,
        },
        {
          protoCode: RemoteStorageErrorCode.UNSPECIFIED,
          expectedCode: Code.Internal,
          expectOutOfScopeMetadata: false,
        },
      ];

      for (const testCase of errorCases) {
        const mockTransport = createMockUnaryTransport((methodName) => {
          if (methodName === 'SaveInspectionToRemoteSync') {
            return create(SaveInspectionToRemoteSyncResponseSchema, {
              jobId: 'job-err',
              isDone: true,
              errorMessage: `error-${testCase.protoCode}`,
              errorCode: testCase.protoCode,
            });
          }
          throw new Error(`Unexpected method: ${methodName}`);
        });
        const interceptor = createLegacyPollingInterceptor(mockTransport, true);
        const clientTransport = createMockStreamTransport(interceptor);
        const client = createClient(RemoteStorageService, clientTransport);

        let caughtError: unknown = null;
        try {
          for await (const res of client.saveInspectionToRemote({
            inspectionId: 'insp-1',
            conflictPolicy: RemoteSaveConflictPolicy.FAIL,
          })) {
            expect(res).toBeDefined();
          }
        } catch (err) {
          caughtError = err;
        }

        expect(caughtError instanceof ConnectError).toBeTrue();
        const connectErr = caughtError as ConnectError;
        expect(connectErr.code).toBe(testCase.expectedCode);
        expect(connectErr.rawMessage).toBe(`error-${testCase.protoCode}`);
        expect(
          connectErr.metadata.get(REMOTE_STORAGE_ERROR_METADATA_HEADER),
        ).toBe(
          testCase.expectOutOfScopeMetadata
            ? REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE
            : null,
        );
      }
    });

    // Verifies aborting during a failing poll exits quietly and swallows cancellation RPC errors cleanly.
    it('exits quietly when aborted during a failing poll and ignores cancel RPC rejection', async () => {
      let pollCalls = 0;
      let cancelAttempted = false;
      const abortCtrl = new AbortController();
      const mockTransport = createMockUnaryTransport((methodName) => {
        if (methodName === 'ImportRemoteInspectionSync') {
          pollCalls++;
          if (pollCalls === 1) {
            return create(ImportRemoteInspectionSyncResponseSchema, {
              jobId: 'job-abort-on-err',
              isDone: false,
            });
          }
          abortCtrl.abort();
          throw new ConnectError('aborted', Code.Canceled);
        }
        if (methodName === 'CancelImportRemoteInspectionSync') {
          cancelAttempted = true;
          throw new ConnectError('cancel failed', Code.Unavailable);
        }
        throw new Error(`Unexpected method: ${methodName}`);
      });
      const interceptor = createLegacyPollingInterceptor(mockTransport, true);
      const clientTransport = createMockStreamTransport(interceptor);
      const client = createClient(RemoteStorageService, clientTransport);
      const received: unknown[] = [];

      for await (const res of client.importRemoteInspection(
        { entryId: 'entry-abort' },
        { signal: abortCtrl.signal },
      )) {
        received.push(res);
      }

      expect(pollCalls).toBe(2);
      expect(received).toEqual([]);
      expect(cancelAttempted).toBeTrue();
    });
  });
});
