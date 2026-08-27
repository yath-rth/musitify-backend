package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Data
@AllArgsConstructor
@Builder
@Entity
@NoArgsConstructor
public class UserActions {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private int id;
    private String userId;
    private String deviceId;
    @Column(unique = true)
    private String uuid;
    private ActionType type;
    private String songUuid;
    private String playlistUuid;
    private String payload;
    private Long createdAt;
}
