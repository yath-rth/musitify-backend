package org.yatharth.musitify.controller;

import java.util.List;
import lombok.AllArgsConstructor;
import org.springframework.http.HttpStatusCode;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;
import org.yatharth.musitify.data.entity.UserActions;
import org.yatharth.musitify.data.repository.UserActionsRepository;
import org.yatharth.musitify.model.MUserAction;
import org.yatharth.musitify.model.payload.UserActionsFetchPayload;
import org.yatharth.musitify.model.payload.UserActionsPayload;

@RestController
@AllArgsConstructor
@RequestMapping("/actions")
public class ActionController {

    private UserActionsRepository userActionsRepository;

    @GetMapping("")
    public ResponseEntity<?> FetchActions(
        @RequestParam int lastFetchedActionId
    ) {
        String user_id = "Yatharth";
        List<MUserAction> newActions = userActionsRepository
            .getUserActionsByIdAfter(lastFetchedActionId, user_id)
            .stream()
            .map(action ->
                MUserAction.builder()
                    .localId(action.getId())
                    .type(action.getType())
                    .uuid(action.getUuid())
                    .createdAt(action.getCreatedAt())
                    .songUuid(action.getSongUuid())
                    .playlistUuid(action.getPlaylistUuid())
                    .payload(action.getPayload())
                    .build()
            )
            .toList();

        return ResponseEntity.ok(
            UserActionsFetchPayload.builder().actions(newActions).build()
        );
    }

    @PostMapping("")
    public ResponseEntity<?> PushActions(
        @RequestBody UserActionsPayload actions
    ) {
        try {
            String userId = "Yatharth";
            List<UserActions> newActions = actions
                .getActions()
                .stream()
                .map(action ->
                    UserActions.builder()
                        .type(action.getType())
                        .uuid(action.getUuid())
                        .songUuid(action.getSongUuid())
                        .playlistUuid(action.getPlaylistUuid())
                        .payload(action.getPayload())
                        .createdAt(action.getCreatedAt())
                        .userId(userId)
                        .deviceId(actions.getDeviceId())
                        .build()
                )
                .toList();
            userActionsRepository.saveAll(newActions);

            return ResponseEntity.ok("Saved successfully");
        } catch (Exception e) {
            return ResponseEntity.status(HttpStatusCode.valueOf(404)).body(
                e.getMessage()
            );
        }
    }
}
