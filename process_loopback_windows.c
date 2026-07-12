//go:build windows

#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <audioclient.h>
#include <objbase.h>
#include <propidl.h>
#include <stdint.h>
#include <stdlib.h>

#include "process_loopback_windows.h"

extern void liveBuddyProcessLoopbackData(uintptr_t token, unsigned char* data, int size, int silent);

typedef struct LBAsyncOperation LBAsyncOperation;
typedef struct LBCompletionHandler LBCompletionHandler;

typedef struct {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(LBAsyncOperation*, REFIID, void**);
    ULONG (STDMETHODCALLTYPE *AddRef)(LBAsyncOperation*);
    ULONG (STDMETHODCALLTYPE *Release)(LBAsyncOperation*);
    HRESULT (STDMETHODCALLTYPE *GetActivateResult)(LBAsyncOperation*, HRESULT*, IUnknown**);
} LBAsyncOperationVtbl;

struct LBAsyncOperation { LBAsyncOperationVtbl* lpVtbl; };

typedef struct {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(LBCompletionHandler*, REFIID, void**);
    ULONG (STDMETHODCALLTYPE *AddRef)(LBCompletionHandler*);
    ULONG (STDMETHODCALLTYPE *Release)(LBCompletionHandler*);
    HRESULT (STDMETHODCALLTYPE *ActivateCompleted)(LBCompletionHandler*, LBAsyncOperation*);
} LBCompletionHandlerVtbl;

struct LBCompletionHandler {
    LBCompletionHandlerVtbl* lpVtbl;
    volatile LONG refs;
    HANDLE completed;
    HRESULT result;
    IAudioClient* audio_client;
};

typedef HRESULT (WINAPI *LBActivateAudioInterfaceAsync)(
    LPCWSTR, REFIID, PROPVARIANT*, LBCompletionHandler*, LBAsyncOperation**);

typedef enum {
    LB_AUDIOCLIENT_ACTIVATION_TYPE_DEFAULT = 0,
    LB_AUDIOCLIENT_ACTIVATION_TYPE_PROCESS_LOOPBACK = 1
} LBActivationType;

typedef enum {
    LB_PROCESS_LOOPBACK_MODE_INCLUDE_TARGET_PROCESS_TREE = 0,
    LB_PROCESS_LOOPBACK_MODE_EXCLUDE_TARGET_PROCESS_TREE = 1
} LBProcessLoopbackMode;

typedef struct {
    DWORD TargetProcessId;
    LBProcessLoopbackMode ProcessLoopbackMode;
} LBProcessLoopbackParams;

typedef struct {
    LBActivationType ActivationType;
    LBProcessLoopbackParams ProcessLoopbackParams;
} LBActivationParams;

static const IID LB_IID_IAudioClient = {0x1CB9AD4C, 0xDBFA, 0x4C32, {0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}};
static const IID LB_IID_IAudioCaptureClient = {0xC8ADBD64, 0xE71E, 0x48A0, {0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}};
static const IID LB_IID_ICompletionHandler = {0x41D949AB, 0x9862, 0x444A, {0x80, 0xF6, 0xC2, 0x61, 0x33, 0x4D, 0xA5, 0xEB}};
static const IID LB_IID_IAgileObject = {0x94EA2B94, 0xE9CC, 0x49E0, {0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90}};
static const WCHAR LB_PROCESS_LOOPBACK_DEVICE[] = L"VAD\\Process_Loopback";

struct LBProcessLoopback {
    HANDLE thread;
    HANDLE stop_event;
    HANDLE ready_event;
    HANDLE samples_event;
    HRESULT result;
    DWORD process_id;
    uintptr_t token;
    IAudioClient* audio_client;
    IAudioCaptureClient* capture_client;
};

static HRESULT STDMETHODCALLTYPE lb_completion_query(LBCompletionHandler* self, REFIID iid, void** object) {
    if (object == NULL) return E_POINTER;
    *object = NULL;
    if (IsEqualIID(iid, &IID_IUnknown) || IsEqualIID(iid, &LB_IID_ICompletionHandler) || IsEqualIID(iid, &LB_IID_IAgileObject)) {
        *object = self;
        InterlockedIncrement(&self->refs);
        return S_OK;
    }
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE lb_completion_addref(LBCompletionHandler* self) {
    return (ULONG)InterlockedIncrement(&self->refs);
}

static ULONG STDMETHODCALLTYPE lb_completion_release(LBCompletionHandler* self) {
    return (ULONG)InterlockedDecrement(&self->refs);
}

static HRESULT STDMETHODCALLTYPE lb_completion_done(LBCompletionHandler* self, LBAsyncOperation* operation) {
    HRESULT activation_result = E_UNEXPECTED;
    IUnknown* activated = NULL;
    HRESULT hr = operation->lpVtbl->GetActivateResult(operation, &activation_result, &activated);
    if (SUCCEEDED(hr)) hr = activation_result;
    if (SUCCEEDED(hr)) hr = IUnknown_QueryInterface(activated, &LB_IID_IAudioClient, (void**)&self->audio_client);
    if (activated != NULL) IUnknown_Release(activated);
    self->result = hr;
    SetEvent(self->completed);
    return S_OK;
}

static LBCompletionHandlerVtbl lb_completion_vtbl = {
    lb_completion_query,
    lb_completion_addref,
    lb_completion_release,
    lb_completion_done
};

static HRESULT lb_activate(LBProcessLoopback* capture) {
    HMODULE mmdevapi = LoadLibraryW(L"mmdevapi.dll");
    if (mmdevapi == NULL) return HRESULT_FROM_WIN32(GetLastError());
    LBActivateAudioInterfaceAsync activate = (LBActivateAudioInterfaceAsync)GetProcAddress(mmdevapi, "ActivateAudioInterfaceAsync");
    if (activate == NULL) {
        HRESULT hr = HRESULT_FROM_WIN32(GetLastError());
        FreeLibrary(mmdevapi);
        return hr;
    }

    LBCompletionHandler* completion = (LBCompletionHandler*)calloc(1, sizeof(LBCompletionHandler));
    if (completion == NULL) {
        FreeLibrary(mmdevapi);
        return E_OUTOFMEMORY;
    }
    completion->lpVtbl = &lb_completion_vtbl;
    completion->refs = 1;
    completion->completed = CreateEventW(NULL, FALSE, FALSE, NULL);
    completion->result = E_PENDING;
    if (completion->completed == NULL) {
        HRESULT hr = HRESULT_FROM_WIN32(GetLastError());
        free(completion);
        FreeLibrary(mmdevapi);
        return hr;
    }

    LBActivationParams params;
    ZeroMemory(&params, sizeof(params));
    params.ActivationType = LB_AUDIOCLIENT_ACTIVATION_TYPE_PROCESS_LOOPBACK;
    params.ProcessLoopbackParams.TargetProcessId = capture->process_id;
    params.ProcessLoopbackParams.ProcessLoopbackMode = LB_PROCESS_LOOPBACK_MODE_EXCLUDE_TARGET_PROCESS_TREE;

    PROPVARIANT variant;
    PropVariantInit(&variant);
    variant.vt = VT_BLOB;
    variant.blob.cbSize = sizeof(params);
    variant.blob.pBlobData = (BYTE*)&params;

    LBAsyncOperation* operation = NULL;
    BOOL activation_timed_out = FALSE;
    HRESULT hr = activate(LB_PROCESS_LOOPBACK_DEVICE, &LB_IID_IAudioClient, &variant, completion, &operation);
    if (SUCCEEDED(hr)) {
        DWORD wait_result = WaitForSingleObject(completion->completed, 10000);
        activation_timed_out = wait_result == WAIT_TIMEOUT;
        hr = wait_result == WAIT_OBJECT_0 ? completion->result : HRESULT_FROM_WIN32(wait_result == WAIT_TIMEOUT ? ERROR_TIMEOUT : GetLastError());
    }
    /* If Windows never completes activation, keep the callback storage alive.
       A tiny one-time leak is safer than a late COM callback using freed memory. */
    if (activation_timed_out) return hr;
    if (operation != NULL) operation->lpVtbl->Release(operation);
    CloseHandle(completion->completed);
    FreeLibrary(mmdevapi);
    if (SUCCEEDED(hr)) capture->audio_client = completion->audio_client;
    else if (completion->audio_client != NULL) IAudioClient_Release(completion->audio_client);
    free(completion);
    return hr;
}

static HRESULT lb_initialize(LBProcessLoopback* capture) {
    HRESULT hr = lb_activate(capture);
    if (FAILED(hr)) return hr;

    WAVEFORMATEX format;
    ZeroMemory(&format, sizeof(format));
    format.wFormatTag = WAVE_FORMAT_PCM;
    format.nChannels = 1;
    format.nSamplesPerSec = 16000;
    format.wBitsPerSample = 16;
    format.nBlockAlign = 2;
    format.nAvgBytesPerSec = 32000;

    hr = IAudioClient_Initialize(capture->audio_client, AUDCLNT_SHAREMODE_SHARED,
        AUDCLNT_STREAMFLAGS_LOOPBACK | AUDCLNT_STREAMFLAGS_EVENTCALLBACK |
        AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY,
        0, 0, &format, NULL);
    if (FAILED(hr)) return hr;
    hr = IAudioClient_GetService(capture->audio_client, &LB_IID_IAudioCaptureClient, (void**)&capture->capture_client);
    if (FAILED(hr)) return hr;
    hr = IAudioClient_SetEventHandle(capture->audio_client, capture->samples_event);
    if (FAILED(hr)) return hr;
    return IAudioClient_Start(capture->audio_client);
}

static void lb_drain(LBProcessLoopback* capture) {
    UINT32 packet_frames = 0;
    while (SUCCEEDED(IAudioCaptureClient_GetNextPacketSize(capture->capture_client, &packet_frames)) && packet_frames > 0) {
        BYTE* data = NULL;
        UINT32 frames = 0;
        DWORD flags = 0;
        HRESULT hr = IAudioCaptureClient_GetBuffer(capture->capture_client, &data, &frames, &flags, NULL, NULL);
        if (FAILED(hr)) return;
        int bytes = (int)(frames * 2);
        liveBuddyProcessLoopbackData(capture->token, data, bytes, (flags & AUDCLNT_BUFFERFLAGS_SILENT) != 0);
        IAudioCaptureClient_ReleaseBuffer(capture->capture_client, frames);
    }
}

static DWORD WINAPI lb_capture_thread(LPVOID parameter) {
    LBProcessLoopback* capture = (LBProcessLoopback*)parameter;
    HRESULT com_result = CoInitializeEx(NULL, COINIT_MULTITHREADED);
    capture->result = lb_initialize(capture);
    SetEvent(capture->ready_event);
    if (SUCCEEDED(capture->result)) {
        HANDLE events[2] = {capture->stop_event, capture->samples_event};
        for (;;) {
            DWORD result = WaitForMultipleObjects(2, events, FALSE, INFINITE);
            if (result == WAIT_OBJECT_0) break;
            if (result == WAIT_OBJECT_0 + 1) lb_drain(capture);
            else break;
        }
        IAudioClient_Stop(capture->audio_client);
    }
    if (capture->capture_client != NULL) IAudioCaptureClient_Release(capture->capture_client);
    if (capture->audio_client != NULL) IAudioClient_Release(capture->audio_client);
    capture->capture_client = NULL;
    capture->audio_client = NULL;
    if (SUCCEEDED(com_result)) CoUninitialize();
    return 0;
}

LBProcessLoopback* lb_process_loopback_start(uint32_t process_id, uintptr_t token, long* error_code) {
    LBProcessLoopback* capture = (LBProcessLoopback*)calloc(1, sizeof(LBProcessLoopback));
    if (capture == NULL) {
        if (error_code != NULL) *error_code = E_OUTOFMEMORY;
        return NULL;
    }
    capture->process_id = process_id;
    capture->token = token;
    capture->stop_event = CreateEventW(NULL, TRUE, FALSE, NULL);
    capture->ready_event = CreateEventW(NULL, TRUE, FALSE, NULL);
    capture->samples_event = CreateEventW(NULL, FALSE, FALSE, NULL);
    if (capture->stop_event == NULL || capture->ready_event == NULL || capture->samples_event == NULL) {
        capture->result = HRESULT_FROM_WIN32(GetLastError());
    } else {
        capture->thread = CreateThread(NULL, 0, lb_capture_thread, capture, 0, NULL);
        if (capture->thread == NULL) capture->result = HRESULT_FROM_WIN32(GetLastError());
        else if (WaitForSingleObject(capture->ready_event, 20000) != WAIT_OBJECT_0) capture->result = HRESULT_FROM_WIN32(ERROR_TIMEOUT);
    }
    if (FAILED(capture->result)) {
        if (error_code != NULL) *error_code = capture->result;
        lb_process_loopback_stop(capture);
        return NULL;
    }
    if (error_code != NULL) *error_code = S_OK;
    return capture;
}

void lb_process_loopback_stop(LBProcessLoopback* capture) {
    if (capture == NULL) return;
    if (capture->stop_event != NULL) SetEvent(capture->stop_event);
    if (capture->thread != NULL) {
        WaitForSingleObject(capture->thread, INFINITE);
        CloseHandle(capture->thread);
    }
    if (capture->stop_event != NULL) CloseHandle(capture->stop_event);
    if (capture->ready_event != NULL) CloseHandle(capture->ready_event);
    if (capture->samples_event != NULL) CloseHandle(capture->samples_event);
    free(capture);
}
