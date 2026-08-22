package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@NoArgsConstructor
@AllArgsConstructor
@Data
@Builder
public class MPlaylist {
    private String id;
    private String name;
    private long created_on;
}
