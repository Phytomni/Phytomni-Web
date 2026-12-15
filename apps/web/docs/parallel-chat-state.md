# Parallel chat state

[ChatUIState](../src/views/chat/types.ts) defines the fields.
[useChatStates](../src/views/chat/composables/useChatStates.ts) creates defaults
on demand in `getChatState(dialogueId)` and exposes computed bindings. Add new
per-dialogue fields there, not in top-level refs or a second state interface.

## State ownership

- `chatStates[dialogueId].renderedChat` owns the live messages, stream
  placeholders, blocks and A2UI surfaces. `currentChat` is a writable computed
  view of the active dialogue. Without an active ID it reads as `null` and
  ignores writes.
- Drafts, mode (Expert by default), selected agent, send status, reactions,
  logs, refresh and artifact state belong to the dialogue. `fileList` holds
  `ResumableUploadItem[]`; `historyQuestion` is `readonly ChatMessage[] | null`,
  not a second mutable transcript.
- [Resumable uploads](../src/views/chat/composables/useResumableUploads.ts)
  aggregate byte progress in `uploadTransfer` for that dialogue. Download
  progress is shared across the application.
- The shell owns `currentChatId`, the URL and scrolling. A background result
  can update its own dialogue without changing the foreground.
- [useExecutionEvents](../src/views/chat/composables/useExecutionEvents.ts)
  tracks V2 runs by execution ID in the owning dialogue. A cancellation
  receipt is not a terminal chat event. Keep following the execution until
  its event stream or persisted snapshot establishes the outcome.

## Switching and asynchronous work

1. **Temporary ID to server ID.** `rekeyChatState(from, to)` moves the same
   record, preserving message and block identity. If the destination already
   exists, `target-collision` leaves both records intact. Moving a key does
   not itself change focus.
2. **History.** [useSelectChat](../src/views/chat/composables/useSelectChat.ts)
   captures the dialogue and checks that its hydration has not been superseded.
   Only a current foreground request may update the URL or scroll after loading.
3. **Refresh.** [useRefreshMessage](../src/views/chat/composables/useRefreshMessage.ts)
   captures the target dialogue and message array before awaiting the update.
   Do not redirect a late result to the newly selected dialogue or send its
   scroll or error feedback there.

## Regression checks

Run from `apps/web/` with the installed dependencies:

```sh
./node_modules/.bin/vitest run tests/unit/views/chat/useChatStates.spec.ts \
  tests/unit/views/chat/useSelectChat.spec.ts tests/unit/views/chat/useRefreshMessage.spec.ts \
  tests/unit/views/chat/useResumableUploads.spec.ts tests/unit/views/chat/useExecutionEvents.spec.ts
```

Check A → B → A identity, temporary ID collisions, out-of-order history,
background refresh and per-dialogue uploads. This focused run does not replace
the [guarded suite and coverage gate](../tests/README.md).
