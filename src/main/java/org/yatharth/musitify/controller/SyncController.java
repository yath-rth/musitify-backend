package org.yatharth.musitify.controller;

import lombok.AllArgsConstructor;
import lombok.RequiredArgsConstructor;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.yatharth.musitify.model.SyncLibraryPayload;
import org.yatharth.musitify.service.SyncService;

@RestController
@RequestMapping("/sync")
@AllArgsConstructor
public class SyncController {

    private SyncService syncService;

    @PostMapping("/bootstrap")
    public ResponseEntity<?> SyncBootStrap(@RequestBody SyncLibraryPayload payload) {
        syncService.syncLibrary(payload);
        return ResponseEntity.ok("Sync BootStrap Success");
    }

}
