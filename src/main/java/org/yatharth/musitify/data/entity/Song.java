package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "Songs")
@NoArgsConstructor
@AllArgsConstructor
@Builder
@Data
public class Song {
    @Id
    private String id;
    private String title;
    private String artist;
    @Column(unique = true)
    private String url;
    @Column(name = "added_on")
    private Long addedOn;
}
