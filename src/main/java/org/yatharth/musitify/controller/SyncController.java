package org.yatharth.musitify.controller;

import lombok.RequiredArgsConstructor;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.yatharth.musitify.model.SyncLibraryPayload;

@RestController
@RequestMapping("/sync")
@RequiredArgsConstructor
public class SyncController {

    @PostMapping("/bootstrap")
    public ResponseEntity<?> SyncBootStrap(@RequestBody SyncLibraryPayload payload){



        return ResponseEntity.ok( "Sync BootStrap Success");
    }

}
