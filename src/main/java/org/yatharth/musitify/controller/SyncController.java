package org.yatharth.musitify.controller;

import lombok.AllArgsConstructor;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;
import org.yatharth.musitify.model.payload.SyncLibraryPayload;
import org.yatharth.musitify.service.SyncService;

@RestController
@RequestMapping("/sync")
@AllArgsConstructor
public class SyncController {

    private SyncService syncService;

    /**
     * API call to sync the entire user libraryīīī
     * Only called on account creation, if user used app offline before registering
     * @param payload - the entire user library
     * @return a lot of things
     */
    @PostMapping("/bootstrap")
    public ResponseEntity<?> SyncBootStrap(@RequestBody SyncLibraryPayload payload) {
        String user_id = "Yatharth";
        syncService.syncLibrary(payload, user_id);

        return ResponseEntity.ok("Sync BootStrap Success");
    }


    /**
     * API call to fetch existing library on the server
     * Only on log in for an existing account
     * @return library stored on the server
     */
    @GetMapping()
    public ResponseEntity<?> FetchLibrary(){
        String user_id = "Yatharth";
        return syncService.fetchLibrary(user_id);
    }

}
