#ifndef LIVEBUDDY_PROCESS_LOOPBACK_WINDOWS_H
#define LIVEBUDDY_PROCESS_LOOPBACK_WINDOWS_H

#include <stdint.h>

typedef struct LBProcessLoopback LBProcessLoopback;

LBProcessLoopback* lb_process_loopback_start(uint32_t process_id, uintptr_t token, long* error_code);
void lb_process_loopback_stop(LBProcessLoopback* capture);

#endif
