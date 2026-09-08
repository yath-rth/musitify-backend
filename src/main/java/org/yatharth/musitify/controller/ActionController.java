package org.yatharth.musitify.controller;

import lombok.AllArgsConstructor;
import org.springframework.http.HttpStatusCode;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;
import org.yatharth.musitify.data.entity.UserActions;
import org.yatharth.musitify.data.repository.UserActionsRepository;
import org.yatharth.musitify.model.MUserAction;
import org.yatharth.musitify.model.payload.UserActionsFetchPayload;
import org.yatharth.musitify.model.payload.UserActionsPayload;
import org.yatharth.musitify.service.ActionsEngine;

import java.util.List;

@RestController
@AllArgsConstructor
@RequestMapping("/actions")
public class ActionController {

    private UserActionsRepository userActionsRepository;
    private ActionsEngine actionsEngine;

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
                                .actionUuid(action.getUuid())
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
//            @RequestParam String userId,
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
                                    .uuid(action.getActionUuid())
                                    .songUuid(action.getSongUuid())
                                    .playlistUuid(action.getPlaylistUuid())
                                    .payload(action.getPayload())
                                    .createdAt(action.getCreatedAt())
                                    .userId(userId)
                                    .deviceId(actions.getDeviceId())
                                    .build()
                    )
                    .toList();
            List<UserActions> addedActions = userActionsRepository.saveAll(newActions);
            actionsEngine.applyActions(addedActions, userId);

            return ResponseEntity.ok("Saved successfully");
        } catch (Exception e) {
            return ResponseEntity.status(HttpStatusCode.valueOf(404)).body(
                    e.getMessage()
            );
        }
    }
}
